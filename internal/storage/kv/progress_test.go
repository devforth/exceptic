package kv

import (
	"testing"
)

// A walk's state reads back as stored: not started, pending at a key, done; anything else is refused.
func TestProgressState(t *testing.T) {
	db, err := OpenDB(newMemoryEngine(), NewSchema())

	if err != nil {
		t.Fatal(err)
	}

	key := db.progressKey("backfill", "ticket", "tickets")

	if position, done, err := readProgress(db, key, "backfill tickets"); err != nil || done || position == nil || len(position) != 0 {
		t.Fatalf("not started: %q %v %v", position, done, err)
	}

	for _, stored := range []Key{K(U64(7)), nil} {
		if err := db.Update(false, func(batch *Batch) error { batch.Put(key, progressState(stored)); return nil }); err != nil {
			t.Fatal(err)
		}

		position, done, err := readProgress(db, key, "backfill tickets")

		if err != nil || done != (stored == nil) || string(position) != string(stored) {
			t.Fatalf("stored %q: read %q %v %v", stored, position, done, err)
		}
	}

	if err := db.Update(false, func(batch *Batch) error { batch.Put(key, []byte("x")); return nil }); err != nil {
		t.Fatal(err)
	}

	if _, _, err := readProgress(db, key, "backfill tickets"); err == nil {
		t.Error("an unknown state was read")
	}
}
