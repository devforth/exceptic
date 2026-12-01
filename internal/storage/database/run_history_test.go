package database

import (
	"context"
	"reflect"
	"testing"

	"github.com/devforth/exceptic/internal/storage/kv"
	"github.com/devforth/exceptic/internal/storage/store"
)

// The copy of the runs in memory reads as the stored ones after every kind of write: a new run
// (the oldest dropped past store.CleanupRunsKept), a batch of the running one, its end.
func TestRunHistoryFollowsWrites(t *testing.T) {
	database := openTest(t)
	same := func(when string) {
		t.Helper()

		stored, err := database.cleanups.Primary().All(database.db)
		kept, keptErr := database.cleanupRuns()

		if err != nil || keptErr != nil {
			t.Fatal(err, keptErr)
		}

		if !reflect.DeepEqual(stored, kept) {
			t.Fatalf("%s: memory %d runs, stored %d", when, len(kept), len(stored))
		}
	}

	for index := range store.CleanupRunsKept + 3 {
		if err := database.saveCleanup(&CleanupRun{Limit: int64(index), Status: cleanupRunning, Reached: 1}); err != nil {
			t.Fatal(err)
		}

		same("a new run")
	}

	runs, err := database.CleanupHistory(context.Background(), 1)

	if err != nil || len(runs) != 1 || runs[0].Limit != store.CleanupRunsKept+2 {
		t.Fatalf("newest %+v, %v", runs, err)
	}

	running := runs[0]
	running.Reached = 5

	if err := database.db.Update(false, func(batch *kv.Batch) error { return database.putRun(batch, running) }); err != nil {
		t.Fatal(err)
	}

	same("a batch")

	if latest, err := database.runningCleanup(); err != nil || latest.Reached != 5 {
		t.Fatalf("running %+v, %v", latest, err)
	}

	if err := database.finishCleanup(&running, nil, ""); err != nil {
		t.Fatal(err)
	}

	same("its end")

	if latest, err := database.runningCleanup(); err != nil || latest.Status != "" {
		t.Fatalf("a finished run reads as running: %+v, %v", latest, err)
	}
}
