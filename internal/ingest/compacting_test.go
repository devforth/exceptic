package ingest

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/fixtures"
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

// At shutdown the pipeline stores the queue in memory before it stops, past a
// compaction that still holds ingest's writes.
func TestShutdownStoresTheQueue(t *testing.T) {
	db := storetest.Open(t)
	storetest.AddProjects(t, db, fixtures.Projects())

	pipeline := NewPipeline(slog.New(slog.DiscardHandler), testSettings(), fixtures.Projects(), db, StoreSink{Logger: slog.New(slog.DiscardHandler)})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() { defer close(done); pipeline.Run(ctx) }()

	release := db.HoldIngest()

	defer release()

	router := http.NewServeMux()
	router.Handle("/api/{projectID}/envelope/{$}", pipeline.Handler())

	server := &testServer{t: t, handler: pipeline.Handler(), pipeline: pipeline, db: db, router: router}

	for range 3 {
		expectAnswer(t, server.post("1", fixtures.BackendKey, eventEnvelope()), http.StatusOK, "", "")
	}

	cancel()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the pipeline did not stop")
	}

	if left := db.InboxBytes(); left != 0 {
		t.Errorf("%d bytes of the queue left at shutdown", left)
	}

	if events, _ := server.stored(); len(events) != 3 {
		t.Errorf("%d events stored at shutdown, want 3", len(events))
	}
}
