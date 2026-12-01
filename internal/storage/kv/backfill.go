package kv

import (
	"bytes"
	"errors"
	"fmt"
)

// Backfill names what a collection gained after records were stored: its
// Group counter (Group true) and the Indexes listed. A database that held
// records then brings them up to date in steps (Collection.BackfillStep),
// one Backfill after the other; until a step reaches a record, the record
// is counted as before for that Backfill. A new database has nothing to
// bring up to date. A backfilled index cannot be unique, and a later gain is
// a new Backfill with its own Name.
type Backfill struct {
	Name    string
	Indexes []string
	Group   bool
}

// The state of a backfill under meta/backfill/<collection>/<name>: done, or the key it goes on from.
const (
	backfillDone    = 'd'
	backfillPending = 'p'
)

func (db *DB) backfillKey(collection, name string) Key {
	return db.meta.With(Text("backfill"), Text(collection), Text(name))
}

// openBackfills reads where each backfill stands; a new database records
// them and the recounts done.
func (schema *Schema) openBackfills(db *DB) error {
	if !db.fresh {
		for _, collection := range schema.collections {
			if err := collection.openBackfill(db); err != nil {
				return err
			}
		}

		return nil
	}

	batch := NewBatch(db.Engine)

	for _, collection := range schema.collections {
		collection.markBackfilled(db, batch)
		collection.markRecounted(db, batch)
	}

	if batch.Len() == 0 {
		return nil
	}

	return db.Write(batch, true)
}

func (collection *Collection[T]) markBackfilled(db *DB, batch *Batch) {
	for _, backfill := range collection.definition.Backfills {
		batch.Put(db.backfillKey(collection.name, backfill.Name), []byte{backfillDone})
	}
}

func (collection *Collection[T]) openBackfill(db *DB) error {
	for number, backfill := range collection.definition.Backfills {
		value, err := db.Get(db.backfillKey(collection.name, backfill.Name))

		switch {
		case errors.Is(err, ErrNotFound):
			start := Key{}
			collection.positions[number].Store(&start)
		case err != nil:
			return err
		case len(value) == 1 && value[0] == backfillDone:
		case len(value) > 0 && value[0] == backfillPending:
			position := Key(bytes.Clone(value[1:]))
			collection.positions[number].Store(&position)
		default:
			return fmt.Errorf("kv: backfill %s: unknown state %q", backfill.Name, value)
		}
	}

	return nil
}

// Backfilled reports whether every record is up to date: every Backfill is done.
func (collection *Collection[T]) Backfilled() bool {
	for number := range collection.positions {
		if collection.positions[number].Load() != nil {
			return false
		}
	}

	return true
}

// reached reports whether the Backfill numbered number has brought the record under primary up to date.
func (collection *Collection[T]) reached(number int, primary []byte) bool {
	position := collection.positions[number].Load()

	return position == nil || bytes.Compare(primary[len(collection.prefix):], *position) < 0
}

// holds says the record under primary has the index key and counts it: an
// index no Backfill added, or one whose Backfill has reached the record.
func (collection *Collection[T]) holds(entry indexKey, primary []byte) bool {
	return entry.backfill < 0 || collection.reached(entry.backfill, primary)
}

// groupCounted says the record under primary is in its Group's counter: no
// Backfill of the Group, or it has reached the record.
func (collection *Collection[T]) groupCounted(primary []byte) bool {
	for number, backfill := range collection.definition.Backfills {
		if backfill.Group && !collection.reached(number, primary) {
			return false
		}
	}

	return true
}

// Indexed says index holds the record under key (without the prefix): it
// was always declared, or its Backfill has reached the record. A walk over
// a backfilled index not done yet misses the records not reached.
func (collection *Collection[T]) Indexed(name string, key Key) bool {
	entry := collection.index(name)

	return entry.backfill < 0 || collection.reached(entry.backfill, collection.primaryKey(key))
}

// BackfillStep brings up to most records up to date in one update, for the
// first Backfill not done, and records where it stopped, so a restart goes
// on from there; true once every Backfill is done.
func (collection *Collection[T]) BackfillStep(db *DB, most int) (bool, error) {
	number := -1

	for candidate := range collection.positions {
		if collection.positions[candidate].Load() != nil {
			number = candidate

			break
		}
	}

	if number < 0 {
		return true, nil
	}

	position := collection.positions[number].Load()

	var next *Key

	err := db.Update(false, func(batch *Batch) error {
		next = nil
		iterator := batch.Iterate(collection.primaryKey(*position), prefixEnd(collection.prefix))
		filled := 0

		for valid := iterator.First(); valid; valid = iterator.Next() {
			if filled == most {
				following := Key(bytes.Clone(iterator.Key()[len(collection.prefix):]))
				next = &following

				break
			}

			if err := collection.fill(batch, number, bytes.Clone(iterator.Key()), iterator.Value()); err != nil {
				return errors.Join(err, iterator.Close())
			}

			filled++
		}

		if err := iterator.Close(); err != nil {
			return err
		}

		state := []byte{backfillDone}

		if next != nil {
			state = append([]byte{backfillPending}, *next...)
		}

		batch.Put(db.backfillKey(collection.name, collection.definition.Backfills[number].Name), state)
		batch.AfterWrite(func() { collection.positions[number].Store(next) })

		return nil
	})

	return err == nil && next == nil && collection.Backfilled(), err
}

// fill adds the index keys the Backfill numbered number added to a stored
// record and the bytes its counters lacked.
func (collection *Collection[T]) fill(batch *Batch, number int, primary, value []byte) error {
	decode := collection.definition.Decode

	if collection.definition.DecodeHead != nil {
		decode = collection.definition.DecodeHead
	}

	record, err := decode(value)

	if err != nil {
		return fmt.Errorf("kv: %s %x: %w", collection.name, primary, err)
	}

	keys := collection.indexKeys(record)
	added := 0

	for _, entry := range keys {
		if entry.backfill == number {
			batch.Put(entry.key, primary)
			added += len(entry.key) + len(primary)
		}
	}

	if collection.definition.Counter != nil {
		batch.Count(collection.definition.Counter(record), int64(added))
	}

	if group := collection.group(record); group != nil {
		if collection.definition.Backfills[number].Group {
			batch.Group(group, int64(recordSize(len(primary), len(value), keys)))
		} else {
			batch.Group(group, int64(added))
		}
	}

	return nil
}
