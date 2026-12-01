package database

import (
	"slices"
	"sync"

	"github.com/devforth/exceptic/internal/storage/kv"
)

// runHistory is the cleanup runs as stored, oldest first, kept in memory. Every batch of a run
// rewrites its record, so under ingest, until a compaction, the files hold thousands of versions
// of it that a walk over the collection steps through (the history page, every pass's
// runningCleanup and pendingCompactions); the store writes them only through putRun and
// saveCleanup, which keep this copy.
type runHistory struct {
	mutex  sync.Mutex
	runs   []CleanupRun
	loaded bool
}

// cleanupRuns is the stored runs, oldest first; the caller must not change them.
func (database *Store) cleanupRuns() ([]CleanupRun, error) {
	history := &database.history

	history.mutex.Lock()
	defer history.mutex.Unlock()

	if !history.loaded {
		runs, err := database.cleanups.Primary().All(database.db)

		if err != nil {
			return nil, err
		}

		history.runs, history.loaded = runs, true
	}

	return slices.Clone(history.runs), nil
}

// putRun saves a run's record in batch, and in the copy once the batch is written.
func (database *Store) putRun(batch *kv.Batch, run CleanupRun) error {
	if err := database.cleanups.Save(batch, run); err != nil {
		return err
	}

	batch.AfterWrite(func() {
		history := &database.history

		history.mutex.Lock()
		defer history.mutex.Unlock()

		index := slices.IndexFunc(history.runs, func(stored CleanupRun) bool { return stored.Sequence == run.Sequence })

		if index >= 0 {
			history.runs[index] = run
		} else {
			// Not in the copy (not read yet, or added meanwhile): read again on the next use.
			history.loaded = false
		}
	})

	return nil
}

// forgetRuns makes the next use read the runs again: a run was added and the oldest dropped.
func (database *Store) forgetRuns() {
	database.history.mutex.Lock()
	database.history.loaded = false
	database.history.mutex.Unlock()
}
