package database

import (
	"testing"

	"github.com/devforth/exceptic/internal/storage/kv"
)

// A database stored before older_event fills it issue by issue, going on
// from its position, and the event steps wait for it.
func TestOlderEventsAreFilled(t *testing.T) {
	database := liveData(t, openTest(t))

	err := database.db.Update(false, func(batch *kv.Batch) error {
		return database.olderEvents.Primary().Each(database.db, func(entry kv.Entry[olderEvent]) (bool, error) {
			database.olderEvents.DeleteEntry(batch, entry)

			return true, nil
		})
	})

	if err != nil {
		t.Fatal(err)
	}

	database.olderReady.Store(false)

	if err := database.db.Update(false, func(batch *kv.Batch) error {
		batch.Delete(database.olderKey)

		return nil
	}); err != nil {
		t.Fatal(err)
	}

	steps := 0

	for done := false; !done; steps++ {
		if done, err = database.fillOlderEvents(database.db, 2); err != nil {
			t.Fatal(err)
		}
	}

	if !database.olderReady.Load() || steps < 2 {
		t.Fatalf("filled in %d steps, ready %v", steps, database.olderReady.Load())
	}

	if problems, err := database.Verify(); err != nil || len(problems) > 0 {
		t.Fatal(problems, err)
	}

	if err := database.loadOlder(); err != nil || !database.olderReady.Load() {
		t.Errorf("after a restart: ready %v, %v", database.olderReady.Load(), err)
	}
}
