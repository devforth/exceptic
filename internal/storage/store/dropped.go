package store

import (
	"math"
	"time"
)

// Dropped is what ingest did not store of a project, or its SDK reported
// not sending, in the last 24 hours, by reason and kind; counted in memory
// (a restart starts again from zero), never stored.
type Dropped struct {
	Reason string // one of DropReasons
	Kind   string // events, logs, or envelopes (refused before they were read)
	Count  int64
}

// The reasons of Dropped.
const (
	DropRateLimit    = "rate_limit"     // over RATE_LIMIT_EVENTS_PER_MINUTE or RATE_LIMIT_LOGS_PER_MINUTE
	DropBusy         = "busy"           // the reading budget used up, or the store failing
	DropQueueShare   = "queue_share"    // the project held its part of the ingest queue
	DropQueueFull    = "queue_full"     // the inbox over its share of MAX_DATABASE_SIZE (config.InboxPercent): storing is behind
	DropCompacting   = "compacting"     // held by a compaction part past config.CompactionWait, or CompactionWaitBytes waiting
	DropTooLarge     = "too_large"      // over 20 MB (413)
	DropInvalid      = "invalid"        // not an envelope, or a body that cannot be decoded (400, 415)
	DropIncomplete   = "incomplete"     // not within 10 s (408), or the client hung up mid-body or waiting
	DropSDKRateLimit = "sdk_rate_limit" // the SDK held back while a rate limit paused it
	DropSDKOverflow  = "sdk_overflow"   // the SDK's queue, buffer or offline cache was full
	DropFull         = "full"           // the data over config.FullLogsPercent (logs) or FullEventsPercent (events) of MAX_DATABASE_SIZE
)

// DropReasons say each reason for people.
var DropReasons = map[string]string{
	DropRateLimit:    "rate limit",
	DropBusy:         "server busy",
	DropQueueShare:   "over its part of the queue",
	DropTooLarge:     "too large",
	DropInvalid:      "unreadable",
	DropIncomplete:   "not received whole",
	DropSDKRateLimit: "held back by the SDK during a rate limit",
	DropSDKOverflow:  "the SDK's queue was full",
	DropFull:         "database full, the cleanup catching up",
	DropQueueFull:    "queue full, storing behind",
	DropCompacting:   "database compacting",
}

// DroppedTotal is the logs and events ingest dropped of a project since its
// streak began, stored; a streak ends after DroppedQuiet without a drop.
type DroppedTotal struct {
	ProjectID int       `json:"project_id"`
	Logs      int64     `json:"logs"`
	Events    int64     `json:"events"`
	Since     time.Time `json:"since"`
	Last      time.Time `json:"last"`
}

// DroppedQuiet ends a streak of DroppedTotal.
const DroppedQuiet = 7 * 24 * time.Hour

// At is the total as it reads at now: none once its streak ended.
func (total DroppedTotal) At(now time.Time) DroppedTotal {
	if total.Last.IsZero() || now.Sub(total.Last) >= DroppedQuiet {
		return DroppedTotal{ProjectID: total.ProjectID}
	}

	return total
}

// Plus adds newer drops; when they come after the streak ended, they start a new one.
func (total DroppedTotal) Plus(newer DroppedTotal) DroppedTotal {
	if newer.Last.IsZero() {
		return total
	}

	if total.At(newer.Since).Last.IsZero() {
		return newer
	}

	total.Logs = min(total.Logs, math.MaxInt64-newer.Logs) + newer.Logs
	total.Events = min(total.Events, math.MaxInt64-newer.Events) + newer.Events

	if newer.Last.After(total.Last) {
		total.Last = newer.Last
	}

	return total
}
