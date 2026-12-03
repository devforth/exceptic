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
