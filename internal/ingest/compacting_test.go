package ingest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/fixtures"
	"github.com/devforth/exceptic/internal/storage/store"
)

// An envelope arriving while a compaction part holds ingest's writes waits
// for the part to end and is answered 200 once it is in the inbox.
func TestEnvelopeWaitsForCompactionPart(t *testing.T) {
	server := newTestServer(t, testSettings())
	release := server.db.HoldIngest()
	answered := make(chan *httptest.ResponseRecorder, 1)

	go func() { answered <- server.post("1", fixtures.BackendKey, eventEnvelope()) }()

	select {
	case response := <-answered:
		release()
		t.Fatalf("answered %d during the part", response.Code)
	case <-time.After(200 * time.Millisecond):
	}

	release()
	expectAnswer(t, <-answered, http.StatusOK, "", "")

	if events, _ := server.stored(); len(events) != 1 {
		t.Errorf("%d events stored, want 1", len(events))
	}

	if dropped := server.handler.dropped.Dropped(1); len(dropped) != 0 {
		t.Errorf("dropped %v", dropped)
	}
}

// Past the longest wait, or over the bytes waiting, an envelope is refused
// as before the wait existed: 429, counted as dropped while compacting.
func TestCompactionWaitIsBounded(t *testing.T) {
	server := queueServer(t, fixtures.Projects())
	server.db.AppendWait = 50 * time.Millisecond
	release := server.db.HoldIngest()

	defer release()

	started := time.Now()

	expectAnswer(t, server.post("1", fixtures.BackendKey, eventEnvelope()), http.StatusTooManyRequests, pauseEverything("5"), "5")

	if waited := time.Since(started); waited < server.db.AppendWait {
		t.Errorf("past the wait answered after %v, want after %v", waited, server.db.AppendWait)
	}

	server.db.AppendWait = time.Minute
	server.db.AppendWaitBytes = 10
	started = time.Now()

	expectAnswer(t, server.post("1", fixtures.BackendKey, eventEnvelope()), http.StatusTooManyRequests, pauseEverything("5"), "5")

	if waited := time.Since(started); waited > 5*time.Second {
		t.Errorf("over the bytes waiting answered after %v, want at once", waited)
	}

	want := []store.Dropped{{Reason: store.DropCompacting, Kind: "events", Count: 2}}

	if got := server.handler.dropped.Dropped(1); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("dropped %v, want %v", got, want)
	}
}

// A client hanging up while its envelope waits stops the wait; the envelope
// counts as not received whole.
func TestHungUpClientStopsWaiting(t *testing.T) {
	server := queueServer(t, fixtures.Projects())
	release := server.db.HoldIngest()

	defer release()

	ctx, cancel := context.WithCancel(context.Background())
	request := newRequest(http.MethodPost, envelopeURL("1", fixtures.BackendKey), eventEnvelope()).WithContext(ctx)

	time.AfterFunc(50*time.Millisecond, cancel)

	if response := server.send(request); response.Code != http.StatusBadRequest {
		t.Fatalf("answered %d, want %d", response.Code, http.StatusBadRequest)
	}

	want := []store.Dropped{{Reason: store.DropIncomplete, Kind: "events", Count: 1}}

	if got := server.handler.dropped.Dropped(1); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("dropped %v, want %v", got, want)
	}

	if held := server.db.InboxBytes(); held != 0 {
		t.Errorf("%d bytes in the inbox", held)
	}
}
