package kv

import "fmt"

// recountBatch is how many records one batch of a recount counts.
const recountBatch = 2000

// Recount runs the recounts (Definition.Recount) left to do, once the
// opener has checked the database is its own, before anything else writes.
func (db *DB) Recount() error {
	for _, collection := range db.schema.collections {
		if err := collection.recount(db); err != nil {
			return err
		}
	}

	return nil
}

// markRecounted records the recount done: a new database has nothing to count.
func (collection *Collection[T]) markRecounted(db *DB, batch *Batch) {
	if name := collection.definition.Recount; name != "" {
		batch.Put(db.progressKey("recount", collection.name, name), progressState(nil))
	}
}

// recount counts the stored records into the tallies (Definition.Recount),
// by DB.Recount before anything else writes: each batch holds its counts and the
// key it goes on from, so a restart goes on there and nothing counts twice.
func (collection *Collection[T]) recount(db *DB) error {
	name := collection.definition.Recount

	if name == "" {
		return nil
	}

	key := db.progressKey("recount", collection.name, name)
	position, done, err := readProgress(db, key, "recount "+name)

	if err != nil || done {
		return err
	}

	for position != nil {
		err := db.Update(true, func(batch *Batch) error {
			var err error

			position, err = collection.step(batch, position, recountBatch, func(primary, value []byte) error {
				record, err := collection.definition.Decode(value)

				if err != nil {
					return fmt.Errorf("kv: %s %x: %w", collection.name, primary, err)
				}

				collection.countRecord(batch, record, 1)

				return nil
			})

			if err != nil {
				return err
			}

			batch.Put(key, progressState(position))

			return nil
		})

		if err != nil {
			return err
		}
	}

	return nil
}
