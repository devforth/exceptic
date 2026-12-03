package ingest

import (
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/devforth/exceptic/internal/storage/database"
)

// The Retry-After of an envelope the queue refuses: the seconds the bytes it
// must free take at the storing rate, within [1, queueRetryMax].
const (
	queueRetryDefault = 10 // while no rate is measured
	queueRetryMax     = 30
	// rateWeight is what each second weighs against the ones before; after
	// rateIdle seconds without storing the rate is measured again.
	rateWeight = 0.3
	rateIdle   = 10
)

// storeRate is the bytes of envelopes stored per second, an average of whole
// seconds (EWMA).
type storeRate struct {
	mutex  sync.Mutex
	second int64   // the Unix second being counted
	bytes  int64   // stored in it
	last   int64   // the last second anything was stored in
	rate   float64 // up to second; 0: none measured
}

// add counts bytes stored at now.
func (measured *storeRate) add(now time.Time, bytes int64) {
	measured.mutex.Lock()
	defer measured.mutex.Unlock()

	measured.advance(now.Unix())
	measured.bytes += bytes
	measured.last = measured.second
}

// perSecond is the rate up to the second before now; 0 when none is measured.
func (measured *storeRate) perSecond(now time.Time) float64 {
	measured.mutex.Lock()
	defer measured.mutex.Unlock()

	measured.advance(now.Unix())

	return measured.rate
}

// advance folds the seconds that ended before second into the rate.
func (measured *storeRate) advance(second int64) {
	if second <= measured.second {
		return
	}

	switch {
	case second-measured.last > rateIdle:
		measured.rate = 0
	case measured.rate == 0:
		measured.rate = float64(measured.bytes)
	default:
		measured.rate = rateWeight*float64(measured.bytes) + (1-rateWeight)*measured.rate
	}

	if empty := second - measured.second - 1; empty > 0 && measured.rate > 0 {
		measured.rate *= math.Pow(1-rateWeight, float64(empty))
	}

	measured.second, measured.bytes = second, 0
}

// retrySeconds is the seconds storing need bytes takes at rate bytes a second, rounded up.
func retrySeconds(need int64, rate float64) int {
	if rate <= 0 {
		return queueRetryDefault
	}

	return int(min(max(math.Ceil(float64(need)/rate), 1), queueRetryMax))
}

// fullWait is the Retry-After of an envelope of size bytes refused by a full
// queue: the bytes that must be stored for it to fit, at least its own; while
// a compaction holds writes nothing is stored, so at least queueRetryDefault.
func (pipeline *Pipeline) fullWait(size int64, held bool) int {
	over := pipeline.store.InboxBytes() + size - pipeline.queueBytes()

	if held {
		over = pipeline.store.MemoryInboxBytes() + size - pipeline.MaxInboxBytes
	}

	return pipeline.wait(max(size, over), 1, held)
}

// shareWait is the Retry-After of an envelope of size bytes refused over its
// project's part: what it must free, at its part of the rate (of the bytes counted).
func (pipeline *Pipeline) shareWait(refusal *database.ShareError, size int64) int {
	part := 1.0

	if refusal.Counted > refusal.Queued {
		part = float64(refusal.Queued) / float64(refusal.Counted)
	}

	return pipeline.wait(refusal.Queued+size-refusal.Own, part, refusal.Held)
}

// wait is the seconds storing need bytes takes at part of the storing rate,
// at least queueRetryDefault while held.
func (pipeline *Pipeline) wait(need int64, part float64, held bool) int {
	seconds := retrySeconds(need, pipeline.rate.perSecond(pipeline.now())*part)

	if held {
		return max(seconds, queueRetryDefault)
	}

	return seconds
}

// waiting is a copy of the refusal that asks to retry in seconds.
func (err *requestError) waiting(seconds int) *requestError {
	refusal := *err
	refusal.retryAfter = strconv.Itoa(seconds)

	return &refusal
}
