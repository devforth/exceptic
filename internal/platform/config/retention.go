package config

import (
	"fmt"
	"math"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
)

// Retention: how much data is kept. The database stays under
// MaxDatabaseBytes: the cleanup (package database) deletes the least useful data
// first when it nears it.
type Retention struct {
	MaxDatabaseBytes int64 // at least MinDatabaseBytes from env; 0 (no limit) only in tests
	// CompactionHoldsIngest (COMPACTION_HOLDS_INGEST, on unless "0"): a
	// compaction holds ingest's writes through its parts (envelopes wait in the
	// queue); without, under ingest a part goes on for as long as data comes and holds the lane.
	CompactionHoldsIngest bool
}

const (
	// LogsPerMessage caps a message logged over and over (the same text
	// with other numbers or IDs) as it is written: its newest copies stay.
	LogsPerMessage = 10
	// EventsPerIssuePerMinute caps the events an issue stores a minute (by
	// receive time); the others count without being stored.
	EventsPerIssuePerMinute = 10

	// The cleanup (database/cleanup.go; order in docs/configuration.md):
	// it starts when the data held reaches CleanupStartPercent of the limit
	// and deletes down to CleanupStopPercent.
	CleanupStartPercent = 90
	CleanupStopPercent  = 70
	// A limit holds when ingest outpaces the cleanup: from FullLogsPercent of
	// it new logs are refused (429), from FullEventsPercent new events too,
	// until the cleanup brings the data under (ingest.Pipeline.full).
	FullLogsPercent   = 100
	FullEventsPercent = 105
	// CleanupFilesPercent: when the files still take more than this part of
	// the limit after compacting, a cleanup runs whatever the data held.
	CleanupFilesPercent = 125
	CleanupAge          = 30 * 24 * time.Hour
	CleanupRecentAge    = 7 * 24 * time.Hour
	OldEventsPerIssue   = 20
	// DeletedProjectKeep: a deleted project's data stays restorable this long, then is purged.
	DeletedProjectKeep = 30 * 24 * time.Hour
	// StalePercent: once deleted and replaced records may take more than
	// this part of the bytes counted, the size check compacts them away.
	StalePercent = 10
)

// DefaultMaxDatabaseBytes is the default of MAX_DATABASE_SIZE.
const DefaultMaxDatabaseBytes = 2 << 30 // 2 GB

// MinDatabaseBytes is the smallest MAX_DATABASE_SIZE: below it the ingest
// queue's share holds only a few of the largest envelopes and the cleanup
// runs nearly all the time.
const MinDatabaseBytes = 500 << 20 // 500 MB

// InboxMemoryPercent of the Go memory limit may wait in the ingest queue in
// memory; what does not fit goes to disk, up to InboxPercent of MAX_DATABASE_SIZE.
const (
	InboxMemoryPercent = 25
	InboxPercent       = 30
)

// DrainTime bounds storing the envelopes being stored at shutdown (the rest of the queue goes to disk).
const DrainTime = 15 * time.Second

// MinInboxSharePercent of the inbox is the least part any active project may
// hold, however many projects share it (ingest's inboxShare).
const MinInboxSharePercent = 5

// The shares hold only from InboxSharesFromPercent of the inbox full, and a
// project may take InboxShareFactor times its part (all of it at most).
const (
	InboxSharesFromPercent = 50
	InboxShareFactor       = 1.5
)

// MaxInboxBytes is the ingest queue in memory: its share of the Go memory limit set now
// (LimitMemory), at most what the fixed users of memory leave, at least least.
func MaxInboxBytes(fixed, least int64) int64 {
	limit := debug.SetMemoryLimit(-1)

	if limit >= 1<<50 {
		limit = DefaultMemoryLimit
	}

	return max(min(limit*InboxMemoryPercent/100, limit-fixed), least)
}

// MaxDiskInboxBytes is the ingest queue on disk, for what does not fit in
// memory: its share of maxDatabaseBytes, or of the default at 0 (tests only).
func MaxDiskInboxBytes(maxDatabaseBytes int64) int64 {
	if maxDatabaseBytes <= 0 {
		maxDatabaseBytes = DefaultMaxDatabaseBytes
	}

	return maxDatabaseBytes * InboxPercent / 100
}

func parseRetention(getenv func(string) string) (Retention, error) {
	retention := Retention{MaxDatabaseBytes: DefaultMaxDatabaseBytes,
		CompactionHoldsIngest: getenv("COMPACTION_HOLDS_INGEST") != "0",
	}

	if value := strings.TrimSpace(getenv("MAX_DATABASE_SIZE")); value != "" {
		size, err := parseSize(value)

		if err != nil {
			return retention, fmt.Errorf("MAX_DATABASE_SIZE: %w", err)
		}

		if size < MinDatabaseBytes {
			return retention, fmt.Errorf("MAX_DATABASE_SIZE: %s is below the minimum %s", FormatSize(size), FormatSize(MinDatabaseBytes))
		}

		retention.MaxDatabaseBytes = size
	}

	return retention, nil
}

var sizeUnits = []struct {
	suffix string
	bytes  int64
}{
	{"TB", 1 << 40},
	{"GB", 1 << 30},
	{"MB", 1 << 20},
	{"KB", 1 << 10},
	{"B", 1},
}

// parseSize reads "500MB", "2GB" or "1.5GB" (binary units: 1 GB = 1024 MB).
func parseSize(value string) (int64, error) {
	upper := strings.ToUpper(strings.ReplaceAll(value, " ", ""))

	for _, unit := range sizeUnits {
		if number, ok := strings.CutSuffix(upper, unit.suffix); ok {
			amount, err := strconv.ParseFloat(number, 64)
			size := amount * float64(unit.bytes)

			// The cap refuses Inf and keeps percents of the size from overflowing.
			if err != nil || math.IsNaN(size) || size < 1 || size > math.MaxInt64/100 {
				break
			}

			return int64(size), nil
		}
	}

	return 0, fmt.Errorf("invalid size %q (e.g. 500MB, 2GB)", value)
}

// FormatSize shows a byte count the way MAX_DATABASE_SIZE is written.
func FormatSize(bytes int64) string {
	for _, unit := range sizeUnits {
		if bytes >= unit.bytes && unit.bytes > 1 {
			return strconv.FormatFloat(float64(bytes)/float64(unit.bytes), 'f', 1, 64) + " " + unit.suffix
		}
	}

	return strconv.FormatInt(bytes, 10) + " B"
}
