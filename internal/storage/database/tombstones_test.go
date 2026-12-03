package database

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/storage/kv"
	"github.com/devforth/exceptic/internal/storage/store"
)

// The cost of an oldest-first walk over deleted, not yet compacted logs, measured only on request:
// TOMBSTONES_DIR=$PWD/data/tombstones [TOMBSTONES_LOGS=200000] go test ./internal/storage/database -run TestTombstoneWalk -v
func TestTombstoneWalk(t *testing.T) {
	dir := os.Getenv("TOMBSTONES_DIR")

	if dir == "" {
		t.Skip("set TOMBSTONES_DIR")
	}

	total := 200_000

	if value, err := strconv.Atoi(os.Getenv("TOMBSTONES_LOGS")); err == nil {
		total = value
	}

	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}

	database, err := Open(dir)

	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = database.Close() }()

	for start := 0; start < total; start += 5000 {
		logs := make([]store.NewLog, 0, 5000)

		for index := start; index < min(start+5000, total); index++ {
			logs = append(logs, store.NewLog{ProjectID: 1, Timestamp: database.now(), Level: "info", Body: fmt.Sprintf("message %d of a usual length for a log line", index),
				TraceID: fmt.Sprintf("trace-%d", index), Fingerprint: fmt.Sprintf("message-%d", index)})
		}

		if err := database.SaveLogs(context.Background(), logs, 0); err != nil {
			t.Fatal(err)
		}
	}

	// The oldest 90% deleted as step 4 deletes them, batch by batch.
	step := database.cleanupSteps(AllProjects)[3]
	deleted, batches := 0, 0

	var position []byte

	for deleted < total*9/10 {
		err := database.update(func(writer *batchWriter) error {
			writer.counted = map[int]*CleanupCounts{}
			cursor := &cleanupCursor{batch: writer.batch, position: position, always: true, until: time.Now().Add(cleanupBatchTime)}
			cursor.records = max(0, deleted+cleanupChunk-total*9/10)
			_, err := step.batch(writer, cursor)
			position, deleted = cursor.position, deleted+writer.count(1).Logs
			batches++

			return err
		})

		if err != nil {
			t.Fatal(err)
		}
	}

	first := func() time.Duration {
		started := time.Now()

		err := oldestFirst(database.db, []kv.Query[logRecord]{database.scope(AllProjects).logs(levelRank("info"))}, func(kv.Entry[logRecord]) bool { return false })

		if err != nil {
			t.Fatal(err)
		}

		return time.Since(started)
	}

	before := first()

	if _, err := database.compact(true, database.logs); err != nil {
		t.Fatal(err)
	}

	after := first()

	t.Logf("%d logs, %d deleted in %d batches; the first live log: %s over the deleted ones, %s once compacted", total, deleted, batches, before, after)
}
