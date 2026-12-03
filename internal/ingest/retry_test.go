package ingest

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/fixtures"
	"github.com/devforth/exceptic/internal/storage/database"
)

// The storing rate is an average of whole seconds, lower for each second
// nothing was stored, and measured again after rateIdle seconds of none.
func TestStoreRate(t *testing.T) {
	start := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	at := func(seconds float64) time.Time { return start.Add(time.Duration(seconds * float64(time.Second))) }

	var measured storeRate

	expect := func(now time.Time, want float64) {
		t.Helper()

		if got := measured.perSecond(now); math.Abs(got-want) > 1e-6 {
			t.Errorf("rate at %s: %v, want %v", now.Format(time.TimeOnly), got, want)
		}
	}

	expect(start, 0)
	measured.add(at(0.2), 600)
	measured.add(at(0.7), 400)
	expect(at(0.9), 0) // the second has not ended
	expect(at(1), 1000)
	measured.add(at(1.5), 2000)
	expect(at(2), rateWeight*2000+(1-rateWeight)*1000)
	expect(at(4), (rateWeight*2000+(1-rateWeight)*1000)*(1-rateWeight)*(1-rateWeight))
	expect(at(1+rateIdle+1), 0)
	measured.add(at(30), 500)
	expect(at(31), 500)
}

// A refused envelope waits for the bytes it must free at the storing rate
// (a project over its part at its part of the rate), within [1, 30] seconds.
func TestQueueRetrySeconds(t *testing.T) {
	if got := retrySeconds(5000, 0); got != queueRetryDefault {
		t.Errorf("no rate: %d, want %d", got, queueRetryDefault)
	}

	for _, test := range []struct {
		need int64
		rate float64
		want int
	}{{3000, 1000, 3}, {3001, 1000, 4}, {1, 1e9, 1}, {1 << 30, 1000, queueRetryMax}} {
		if got := retrySeconds(test.need, test.rate); got != test.want {
			t.Errorf("%d bytes at %v a second: %d s, want %d", test.need, test.rate, got, test.want)
		}
	}

	server := queueServer(t, fixtures.Projects())
	pipeline := server.pipeline
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	pipeline.now = func() time.Time { return now }
	pipeline.MaxInboxBytes, pipeline.MaxDiskInboxBytes = 2000, 0

	// Project 1 queues 3000 bytes, project 2 1000: the queue is 2000 over its bound.
	for _, projectID := range []int{1, 1, 1, 2} {
		if _, err := server.db.Append(projectID, now, make([]byte, 1000-database.MemoryEntryOverhead)); err != nil {
			t.Fatal(err)
		}
	}

	if got := pipeline.fullWait(1000, false); got != queueRetryDefault {
		t.Errorf("full queue without a rate: %d s, want %d", got, queueRetryDefault)
	}

	pipeline.rate = storeRate{} // the read above began the current second
	pipeline.rate.add(now.Add(-time.Second), 1000)

	// 4000 queued + 1000 - 2000 = 3000 bytes at 1000 a second.
	if got := pipeline.fullWait(1000, false); got != 3 {
		t.Errorf("full queue: %d s, want 3", got)
	}

	// 3000 + 1000 - 2000 = 2000 bytes at 3/4 of the rate: 2.7 s.
	if got := pipeline.shareWait(&database.ShareError{Queued: 3000, Own: 2000, Counted: 4000}, 1000); got != 3 {
		t.Errorf("over its part: %d s, want 3", got)
	}

	pipeline.rate = storeRate{}
	pipeline.rate.add(now.Add(-time.Second), 10)

	if got := pipeline.shareWait(&database.ShareError{Queued: 3000, Own: 2000, Counted: 4000}, 1000); got != queueRetryMax {
		t.Errorf("over its part at a slow rate: %d s, want %d", got, queueRetryMax)
	}
}

// The handler sends the computed pause as Retry-After and in X-Sentry-Rate-Limits.
func TestQueueRefusalCarriesTheComputedPause(t *testing.T) {
	server := queueServer(t, fixtures.Projects())
	pipeline := server.pipeline
	entry := entrySize(t, eventEnvelope())
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	pipeline.now = func() time.Time { return now }
	pipeline.MaxInboxBytes, pipeline.MaxDiskInboxBytes = 3*entry, 0
	// Half an envelope a second.
	pipeline.rate.add(now.Add(-time.Second), entry/2)

	// Memory takes an entry while it holds at most its bound: 4 of them.
	for range 4 {
		expectAnswer(t, server.post("1", fixtures.BackendKey, eventEnvelope()), http.StatusOK, "", "")
	}

	// 4 queued + 1 - 3 = 2 envelopes to store at half an envelope a second.
	seconds := strconv.Itoa(int(math.Ceil(float64(2*entry) / float64(entry/2))))
	expectAnswer(t, server.post("1", fixtures.BackendKey, eventEnvelope()), http.StatusTooManyRequests, pauseEverything(seconds), seconds)
}

// While a compaction holds writes nothing is stored, whatever the rate says:
// a refused app waits at least queueRetryDefault.
func TestRefusalDuringAHoldWaitsTheDefault(t *testing.T) {
	server := queueServer(t, fixtures.Projects())
	pipeline := server.pipeline
	entry := entrySize(t, eventEnvelope())
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	pipeline.now = func() time.Time { return now }
	pipeline.MaxInboxBytes, pipeline.MaxDiskInboxBytes = 3*entry, 1000*entry
	// Fast enough that any envelope would fit in a second.
	pipeline.rate.add(now.Add(-time.Second), 1000*entry)

	release := server.db.HoldIngest()

	t.Cleanup(release)

	for accepted := 0; ; accepted++ {
		response := server.post("1", fixtures.BackendKey, eventEnvelope())

		if response.Code == http.StatusOK {
			if accepted > 10 {
				t.Fatal("never refused")
			}

			continue
		}

		seconds := strconv.Itoa(queueRetryDefault)
		expectAnswer(t, response, http.StatusTooManyRequests, pauseEverything(seconds), seconds)

		break
	}
}

// The writer counts the bytes of the envelopes it stored.
func TestStoringMeasuresTheRate(t *testing.T) {
	server := queueServer(t, fixtures.Projects())
	pipeline := server.pipeline
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	pipeline.now = func() time.Time { return now }

	for range 3 {
		expectAnswer(t, server.post("1", fixtures.BackendKey, eventEnvelope()), http.StatusOK, "", "")
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() { defer close(done); pipeline.Run(ctx) }()

	t.Cleanup(func() { cancel(); <-done })

	if err := pipeline.WaitStored(ctx); err != nil {
		t.Fatal(err)
	}

	if got, want := pipeline.rate.perSecond(now.Add(time.Second)), float64(3*entrySize(t, eventEnvelope())); got != want {
		t.Errorf("rate %v, want %v", got, want)
	}
}
