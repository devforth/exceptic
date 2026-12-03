package ingest

import (
	"context"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/fixtures"
	"github.com/devforth/exceptic/internal/storage/storetest"
)

// A stop with a backlog behind a held writer loses no accepted
// envelope and returns in seconds, not after the whole drain time.
func TestStopWithABacklogIsQuickAndLosesNothing(t *testing.T) {
	db := storetest.Open(t)
	storetest.AddProjects(t, db, fixtures.Projects())

	start := func(narrow bool) (*testServer, context.CancelFunc, chan struct{}) {
		pipeline := NewPipeline(slog.New(slog.DiscardHandler), testSettings(), fixtures.Projects(), db, StoreSink{Logger: slog.New(slog.DiscardHandler)})

		if narrow {
			pipeline.BatchSize, pipeline.ParseBytes = 64, int64(len(eventEnvelope())+64)
		}

		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})

		go func() { defer close(done); pipeline.Run(ctx) }()

		router := http.NewServeMux()
		router.Handle("/api/{projectID}/envelope/{$}", pipeline.Handler())

		return &testServer{t: t, handler: pipeline.Handler(), pipeline: pipeline, db: db, router: router}, cancel, done
	}

	const sent = 200

	server, cancel, done := start(true)
	release := db.HoldIngest()

	for range sent {
		expectAnswer(t, server.post("1", fixtures.BackendKey, eventEnvelope()), http.StatusOK, "", "")
	}

	time.Sleep(200 * time.Millisecond)

	began := time.Now()

	cancel()

	select {
	case <-done:
	case <-time.After(20 * time.Second):
		release()
		t.Fatal("the pipeline did not stop within 20 s")
	}

	took := time.Since(began)

	release()

	if took > 3*time.Second {
		t.Errorf("the stop took %v, want under 3 s", took)
	}

	afterStop, spilled := countedEvents(t, db), db.DiskInboxBytes()

	if db.MemoryInboxBytes() != 0 {
		t.Errorf("%d bytes left in memory after the stop", db.MemoryInboxBytes())
	}

	server, cancel, done = start(false)

	defer func() { cancel(); <-done }()

	server.waitStored()

	if counted := countedEvents(t, db); counted != sent || db.InboxBytes() != 0 {
		t.Errorf("%d events counted after the next start (%d after the stop), want %d; %d bytes left", counted, afterStop, sent, db.InboxBytes())
	}

	t.Logf("stop took %v; %d stored before the stop, %d bytes spilled to disk and stored at the next start", took, afterStop, spilled)
}
