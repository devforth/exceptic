package kv

import (
	"bytes"
	"errors"
	"fmt"
)

// The state of a backfill or recount under meta/<kind>/<collection>/<name>: done, or the key it goes on from.
const (
	progressDone    = 'd'
	progressPending = 'p'
)

func (db *DB) progressKey(kind, collection, name string) Key {
	return db.meta.With(Text(kind), Text(collection), Text(name))
}

// readProgress reads the key a walk goes on from: Key{} when never started, done once finished.
func readProgress(db *DB, key Key, what string) (position Key, done bool, err error) {
	value, err := db.Get(key)

	switch {
	case errors.Is(err, ErrNotFound):
		return Key{}, false, nil
	case err != nil:
		return nil, false, err
	case len(value) == 1 && value[0] == progressDone:
		return nil, true, nil
	case len(value) > 0 && value[0] == progressPending:
		return Key(bytes.Clone(value[1:])), false, nil
	default:
		return nil, false, fmt.Errorf("kv: %s: unknown state %q", what, value)
	}
}

// progressState is the stored state of a walk going on from next, done when next is nil.
func progressState(next Key) []byte {
	if next == nil {
		return []byte{progressDone}
	}

	return append([]byte{progressPending}, next...)
}

// step visits up to most records from the key from (without the prefix) and
// returns the key the next step goes on from, nil once none is left.
func (collection *Collection[T]) step(batch *Batch, from Key, most int, visit func(primary, value []byte) error) (Key, error) {
	iterator := batch.Iterate(collection.primaryKey(from), prefixEnd(collection.prefix))
	visited := 0

	for valid := iterator.First(); valid; valid = iterator.Next() {
		if visited == most {
			next := Key(bytes.Clone(iterator.Key()[len(collection.prefix):]))

			return next, iterator.Close()
		}

		if err := visit(iterator.Key(), iterator.Value()); err != nil {
			return nil, errors.Join(err, iterator.Close())
		}

		visited++
	}

	return nil, iterator.Close()
}
