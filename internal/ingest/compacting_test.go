package ingest

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/fixtures"
	"github.com/devforth/exceptic/internal/storage/database"
	"github.com/devforth/exceptic/internal/storage/store"
	"github.com/devforth/exceptic/internal/storage/storetest"
)

// An envelope arriving while a compaction holds ingest's writes is answered
// 200 at once: the queue is in memory; it is stored once the compaction ends.
func TestEnvelopeAcceptedDuringCompaction(t *testing.T) {
	server := newTestServer(t, testSettings())
	release := server.db.HoldIngest()
	answered := make(chan *httptest.ResponseRecorder, 1)

	go func() { answered <- server.post("1", fixtures.BackendKey, eventEnvelope()) }()

	select {
	case response := <-answered:
		expectAnswer(t, response, http.StatusOK, "", "")
	case <-time.After(5 * time.Second):
		release()
		t.Fatal("no answer while a compaction held ingest")
	}

	time.Sleep(100 * time.Millisecond)

	if held := server.db.InboxBytes(); held == 0 {
		t.Error("the envelope left the queue during the compaction")
	}

	release()
	server.waitStored()

	if events, _ := server.stored(); len(events) != 1 {
		t.Errorf("%d events stored, want 1", len(events))
	}

	if dropped := server.handler.dropped.Dropped(1); len(dropped) != 0 {
		t.Errorf("dropped %v", dropped)
	}
}

// At shutdown the queue in memory goes to disk, past a compaction that holds
// ingest's writes; the next start stores it.
func TestShutdownSpillsTheQueue(t *testing.T) {
	db := storetest.Open(t)
	storetest.AddProjects(t, db, fixtures.Projects())

	start := func(narrow bool) (*testServer, context.CancelFunc, chan struct{}) {
		pipeline := NewPipeline(slog.New(slog.DiscardHandler), testSettings(), fixtures.Projects(), db, StoreSink{Logger: slog.New(slog.DiscardHandler)})

		// One envelope parsed and one batch at a time: most stay queued while the writer is held.
		if narrow {
			pipeline.BatchSize, pipeline.ParseBytes = 1, 1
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

	cancel()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the pipeline did not stop")
	}

	release()

	if db.MemoryInboxBytes() != 0 {
		t.Errorf("%d bytes left in memory at shutdown", db.MemoryInboxBytes())
	}

	if counted := countedEvents(t, db); db.DiskInboxBytes() == 0 || counted == sent {
		t.Fatalf("%d events counted, %d bytes on disk: nothing was spilled", counted, db.DiskInboxBytes())
	}

	server, cancel, done = start(false)

	defer func() { cancel(); <-done }()

	server.waitStored()

	if counted := countedEvents(t, db); counted != sent || db.InboxBytes() != 0 {
		t.Errorf("%d events counted after the next start, want %d; %d bytes left", counted, sent, db.InboxBytes())
	}
}

// What does not fit in memory goes to disk and is stored from there.
func TestQueueSpillsToDiskAndIsStored(t *testing.T) {
	server := newTestServer(t, testSettings())
	server.pipeline.MaxInboxBytes = 0

	const sent = 50

	for range sent {
		expectAnswer(t, server.post("1", fixtures.BackendKey, eventEnvelope()), http.StatusOK, "", "")
	}

	server.waitStored()

	if counted := countedEvents(t, server.db); counted != sent || server.db.InboxBytes() != 0 {
		t.Errorf("%d events counted of %d, %d bytes left", counted, sent, server.db.InboxBytes())
	}
}

// countedEvents sums the issues' event counts: an issue stores 10 events a minute, counting the rest.
func countedEvents(t *testing.T, db *database.Store) int {
	t.Helper()

	issues, err := db.ListIssues(context.Background(), store.IssueFilter{Limit: 100})

	if err != nil {
		t.Fatal(err)
	}

	counted := 0

	for _, issue := range issues {
		counted += issue.EventCount
	}

	return counted
}
