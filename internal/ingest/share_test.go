package ingest

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/fixtures"
	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/store"
	"github.com/devforth/exceptic/internal/storage/storetest"
)

// queueServer is the handler with a pipeline that does not run, so what it
// accepts stays in the inbox.
func queueServer(t *testing.T, projects config.Projects) *testServer {
	t.Helper()

	db := storetest.Open(t)
	storetest.AddProjects(t, db, projects)
	pipeline := NewPipeline(slog.New(slog.DiscardHandler), testSettings(), projects, db, StoreSink{Logger: slog.New(slog.DiscardHandler)})
	// The queue in memory only, as these tests size it.
	pipeline.MaxDiskInboxBytes = 0
	router := http.NewServeMux()
	router.Handle("/api/{projectID}/envelope/{$}", pipeline.Handler())

	return &testServer{t: t, handler: pipeline.Handler(), pipeline: pipeline, db: db, router: router}
}

// entrySize is what an envelope of body posted as the SDKs post it counts in the queue in memory.
func entrySize(t *testing.T, body []byte) int64 {
	t.Helper()

	server := queueServer(t, fixtures.Projects())
	expectAnswer(t, server.post("1", fixtures.BackendKey, body), http.StatusOK, "", "")

	return server.db.MemoryInboxBytes()
}

// A project flooding the queue is refused once it holds its share (1.5
// times its half), while the other connected project is still accepted.
func TestFloodHoldsOnlyItsShare(t *testing.T) {
	server := queueServer(t, fixtures.Projects())
	entry := entrySize(t, eventEnvelope())
	server.pipeline.MaxInboxBytes = 10 * entry

	expectAnswer(t, server.post("2", fixtures.BrowserKey, eventEnvelope()), http.StatusOK, "", "")

	accepted := 0

	for ; accepted < 20; accepted++ {
		if response := server.post("1", fixtures.BackendKey, eventEnvelope()); response.Code != http.StatusOK {
			expectAnswer(t, response, http.StatusTooManyRequests, pauseEverything(strconv.Itoa(queueRetryDefault)), strconv.Itoa(queueRetryDefault))

			break
		}
	}

	if held := server.db.InboxBytesOf(1); accepted != 7 || held != 7*entry {
		t.Errorf("the flooding project queued %d envelopes, %d bytes; want 7, %d", accepted, held, 7*entry)
	}

	expectAnswer(t, server.post("2", fixtures.BrowserKey, eventEnvelope()), http.StatusOK, "", "")

	want := []store.Dropped{{Reason: store.DropQueueShare, Kind: "events", Count: 1}}

	if got := server.handler.dropped.Dropped(1); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("dropped %v, want %v", got, want)
	}
}

// While a compaction holds writes only memory takes entries, so the parts are
// of memory: a flood still holds back only its own project.
func TestFloodDuringAHoldHoldsOnlyItsShare(t *testing.T) {
	server := queueServer(t, fixtures.Projects())
	entry := entrySize(t, eventEnvelope())
	server.pipeline.MaxInboxBytes, server.pipeline.MaxDiskInboxBytes = 10*entry, 1000*entry
	release := server.db.HoldIngest()

	t.Cleanup(release)
	expectAnswer(t, server.post("2", fixtures.BrowserKey, eventEnvelope()), http.StatusOK, "", "")

	accepted := 0

	for ; accepted < 20; accepted++ {
		if response := server.post("1", fixtures.BackendKey, eventEnvelope()); response.Code != http.StatusOK {
			break
		}
	}

	if accepted != 7 {
		t.Errorf("the flooding project queued %d envelopes during the hold, want 7 (its part of memory)", accepted)
	}

	expectAnswer(t, server.post("2", fixtures.BrowserKey, eventEnvelope()), http.StatusOK, "", "")

	want := []store.Dropped{{Reason: store.DropQueueShare, Kind: "events", Count: 1}}

	if got := server.handler.dropped.Dropped(1); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("dropped %v, want %v", got, want)
	}
}

// A project alone has the whole queue as its part: a full queue refuses it as full.
func TestLoneProjectIsRefusedAsQueueFull(t *testing.T) {
	server := queueServer(t, fixtures.Projects())
	entry := entrySize(t, eventEnvelope())
	server.pipeline.MaxInboxBytes = 3 * entry

	for accepted := 0; ; accepted++ {
		if response := server.post("1", fixtures.BackendKey, eventEnvelope()); response.Code != http.StatusOK {
			break
		}

		if accepted > 10 {
			t.Fatal("never refused")
		}
	}

	want := []store.Dropped{{Reason: store.DropQueueFull, Kind: "events", Count: 1}}

	if got := server.handler.dropped.Dropped(1); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("dropped %v, want %v", got, want)
	}
}

// The queue is split among the active projects by their disk shares.
func TestInboxShares(t *testing.T) {
	projects := config.Projects{{ID: 1, Name: "one", PublicKey: "key1", DiskShare: 100}, {ID: 2, Name: "two", PublicKey: "key2", DiskShare: 50}, {ID: 3, Name: "three", PublicKey: "key3", Paused: true}, {ID: 4, Name: "four", PublicKey: "key4"}}
	server := queueServer(t, projects)
	pipeline := server.pipeline
	pipeline.MaxInboxBytes = 3000
	now := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)

	expect := func(project config.Project, want int64) {
		t.Helper()

		if got := pipeline.inboxShare(project); got != want {
			t.Errorf("project %d: share %d, want %d", project.ID, got, want)
		}
	}

	// Alone (a paused project does not count), a project has the whole queue;
	// a share is InboxShareFactor times its part.
	_, _ = server.db.MarkContact(1, "key1", now)
	_, _ = server.db.MarkContact(3, "key3", now)

	expect(projects[0], 3000)

	// Connected, 50% weighs half as much as 100%.
	_, _ = server.db.MarkContact(2, "key2", now)

	expect(projects[0], 3000)
	expect(projects[1], 1500)

	// Data counts without a connection (a DSN reset), once read again.
	if err := server.db.SaveLogs(context.Background(), []store.NewLog{{ProjectID: 4, Timestamp: now, Level: "info", Body: "hello", Attributes: []byte("{}")}}, 0); err != nil {
		t.Fatal(err)
	}

	expect(projects[0], 3000)
	pipeline.readWithData(context.Background())
	expect(projects[0], 1800)
	expect(projects[1], 900)

	// Among many, a small share keeps config.MinInboxSharePercent of the queue:
	// 5% of 3000, more than 1.5 times its 5/255 of it.
	expect(config.Project{ID: 5, Name: "five", PublicKey: "key5", DiskShare: 5}, 3000*config.MinInboxSharePercent/100)
}

// Every byte a project queued is freed once the pipeline stored its envelopes.
func TestQueuedBytesReturnToZero(t *testing.T) {
	server := newTestServer(t, testSettings())

	for range 5 {
		expectAnswer(t, server.post("1", fixtures.BackendKey, eventEnvelope()), http.StatusOK, "", "")
		expectAnswer(t, server.post("2", fixtures.BrowserKey, logEnvelope(2, false)), http.StatusOK, "", "")
	}

	server.waitStored()

	for _, project := range []int{0, 1, 2} {
		if held := server.db.InboxBytesOf(project); held != 0 {
			t.Errorf("project %d still holds %d bytes", project, held)
		}
	}
}
