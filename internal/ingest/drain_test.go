package ingest

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"golang.org/x/sync/semaphore"

	"github.com/devforth/exceptic/internal/fixtures"
	"github.com/devforth/exceptic/internal/storage/storetest"
)

// Once the drain's deadline ended the writer's context, batches not tried yet
// are not written (the stop ends in time) and their events count as dropped.
func TestWriterStopsAtTheDrainDeadline(t *testing.T) {
	db := storetest.Open(t)
	storetest.AddProjects(t, db, fixtures.Projects())
	pipeline := NewPipeline(slog.New(slog.DiscardHandler), testSettings(), fixtures.Projects(), db, StoreSink{Logger: slog.New(slog.DiscardHandler)})
	pipeline.BatchSize = 4

	const waiting = 40

	budget := semaphore.NewWeighted(pipeline.ParseBytes)
	results := make(chan processed, waiting)

	for range waiting {
		entry, err := db.Append(1, time.Now(), eventEnvelope())

		if err != nil {
			t.Fatal(err)
		}

		db.TakeInbox(1)

		_ = budget.Acquire(context.Background(), pipeline.weight(entry.Size))

		result, ok := pipeline.process(entry)

		if !ok {
			t.Fatal("entry not processed")
		}

		results <- result
	}

	close(results)

	ended, cancel := context.WithCancel(context.Background())
	cancel()
	pipeline.write(ended, results, budget)

	if counted := countedEvents(t, db); counted != 0 {
		t.Errorf("%d of %d events written after the drain's deadline", counted, waiting)
	}

	if lost := pipeline.Dropped().Unsaved()[1].Events; lost != waiting {
		t.Errorf("%d events counted as dropped, want %d", lost, waiting)
	}
}

// endingContext ends after its first live checks, as the drain's deadline coming mid-batch.
type endingContext struct {
	context.Context
	live *int
}

func (ending endingContext) Err() error {
	if *ending.live > 0 {
		*ending.live--

		return nil
	}

	return context.Canceled
}

// A batch written one envelope at a time (one of them cannot be encoded) and
// cut by the drain's deadline counts as dropped only what it did not store.
func TestCutBatchLosesOnlyWhatItDidNotStore(t *testing.T) {
	db := storetest.Open(t)
	storetest.AddProjects(t, db, fixtures.Projects())
	pipeline := NewPipeline(slog.New(slog.DiscardHandler), testSettings(), fixtures.Projects(), db, StoreSink{Logger: slog.New(slog.DiscardHandler)})
	budget := semaphore.NewWeighted(pipeline.ParseBytes)
	results := make(chan processed, 3)

	for index := range 3 {
		entry, err := db.Append(1, time.Now(), eventEnvelope())

		if err != nil {
			t.Fatal(err)
		}

		db.TakeInbox(1)

		_ = budget.Acquire(context.Background(), pipeline.weight(entry.Size))

		result, ok := pipeline.process(entry)

		if !ok {
			t.Fatal("entry not processed")
		}

		if index == 1 {
			result.Events[0].Timestamp = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) // JSON cannot encode it
		}

		results <- result
	}

	close(results)

	live := 2 // the batch, then the first envelope alone
	pipeline.write(endingContext{context.Background(), &live}, results, budget)

	if counted := countedEvents(t, db); counted != 1 || pipeline.stored.Load() != 1 {
		t.Fatalf("%d events stored, %d envelopes counted stored; want the first", counted, pipeline.stored.Load())
	}

	if lost := pipeline.Dropped().Unsaved()[1].Events; lost != 2 {
		t.Errorf("%d events counted as dropped, want the 2 not stored", lost)
	}
}
