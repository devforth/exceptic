package database

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/kv"
	"github.com/devforth/exceptic/internal/storage/store"
)

// dropIssueRecord deletes an issue's record with its mark, as a deletion
// of the store that forgot its events and status changes would.
func dropIssueRecord(t *testing.T, database *Store, issue *issueRecord) string {
	t.Helper()

	err := database.db.Update(true, func(batch *kv.Batch) error {
		if _, err := database.issues.DeleteKey(batch, database.issues.KeyOf(*issue)); err != nil {
			return err
		}

		return database.goneIssues.Save(batch, goneIssue{IssueID: issue.ID, ProjectID: issue.ProjectID})
	})

	if err != nil {
		t.Fatal(err)
	}

	return issue.ID
}

func recordsOf(t *testing.T, database *Store, issueID string) (events, changes int) {
	t.Helper()

	events, _, err := database.events.Primary(kv.Text(issueID)).Count(database.db, 0)

	if err == nil {
		changes, _, err = database.status.Primary(kv.Text(issueID)).Count(database.db, 0)
	}

	if err != nil {
		t.Fatal(err)
	}

	return events, changes
}

func flipStatus(t *testing.T, database *Store, id string) {
	t.Helper()

	for _, status := range []string{store.StatusResolved, store.StatusUnresolved} {
		if _, err := database.SetIssuesStatus(context.Background(), []string{id}, status, store.IgnoreBound{}, store.Actor{Source: store.SourceUI}); err != nil {
			t.Fatal(err)
		}
	}
}

// sweepBatch runs one batch of the orphan sweep from position, as if records were already done in it.
func sweepBatch(t *testing.T, database *Store, position []byte, records int) ([]byte, bool) {
	t.Helper()

	var finished bool

	cursor := &cleanupCursor{position: position, always: true, records: records}

	err := database.update(func(writer *batchWriter) error {
		var err error

		cursor.batch = writer.batch
		finished, err = database.deleteOrphans(writer, cursor)

		return err
	})

	if err != nil {
		t.Fatal(err)
	}

	return cursor.position, finished
}

// The orphan sweep deletes the records of missing issues, over several
// batches, warns, and leaves everything else.
func TestSweepOrphans(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))
	writeEvents(t, database, "lost", "error", 2*cleanupChunk+500)
	writeEvents(t, database, "small-lost", "error", 3)
	writeEvents(t, database, "kept", "error", 4)

	for _, fingerprint := range []string{"lost", "kept"} {
		flipStatus(t, database, storedIssue(database, fingerprint).ID)
	}

	kept := storedIssue(database, "kept").ID
	lost := []string{dropIssueRecord(t, database, storedIssue(database, "lost")), dropIssueRecord(t, database, storedIssue(database, "small-lost"))}

	var logs strings.Builder

	if err := database.SweepOrphans(ctx, slog.New(slog.NewTextHandler(&logs, nil))); err != nil {
		t.Fatal(err)
	}

	for _, id := range lost {
		if events, changes := recordsOf(t, database, id); events+changes > 0 {
			t.Errorf("missing issue %s keeps %d events and %d status changes", id, events, changes)
		}
	}

	if events, changes := recordsOf(t, database, kept); events != 4 || changes != 2 {
		t.Errorf("kept issue has %d events and %d status changes, want 4 and 2", events, changes)
	}

	if !strings.Contains(logs.String(), "only a bug leaves") {
		t.Errorf("no warning: %s", logs.String())
	}
}

// While envelopes come, the sweep waits for a quiet moment, then runs, or
// runs anyway once none has finished for a day.
func TestSweepOrphansWaitsForQuietIngest(t *testing.T) {
	defer func(was time.Duration) { quietFor = was }(quietFor)

	quietFor = time.Hour
	database := openTest(t)
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))
	writeEvents(t, database, "lost", "error", 3)
	lost := dropIssueRecord(t, database, storedIssue(database, "lost"))

	if _, err := database.Append(1, database.now(), []byte(`{"envelope":1}`)); err != nil {
		t.Fatal(err)
	}

	if err := database.SweepOrphans(context.Background(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}

	if events, _ := recordsOf(t, database, lost); events != 3 {
		t.Fatalf("the sweep ran under ingest: %d of 3 events left", events)
	}

	// A day without a finished sweep: it runs under ingest too.
	clockAt(database, time.Unix(0, database.orphansSweptAt.Load()).Add(config.OrphanSweepForcedAfter))

	if err := database.SweepOrphans(context.Background(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}

	if events, _ := recordsOf(t, database, lost); events != 0 {
		t.Fatalf("an overdue sweep left %d events", events)
	}

	// Then it waits for quiet ingest again.
	writeEvents(t, database, "lost again", "error", 3)
	lost = dropIssueRecord(t, database, storedIssue(database, "lost again"))

	if err := database.SweepOrphans(context.Background(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}

	if events, _ := recordsOf(t, database, lost); events != 3 {
		t.Fatalf("a sweep after a finished one ran under ingest: %d of 3 events left", events)
	}

	// Quiet again: the next sweep takes them.
	quietFor = 0

	if err := database.SweepOrphans(context.Background(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}

	if events, _ := recordsOf(t, database, lost); events != 0 {
		t.Fatalf("a quiet sweep left %d events", events)
	}
}

// A batch stopped in the middle of a missing issue's events goes on after
// the last one it deleted, and a batch stopped between issues at the next.
func TestCleanupOrphansGoOn(t *testing.T) {
	database := openTest(t)
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))
	writeEvents(t, database, "lost", "error", 30)
	writeEvents(t, database, "other", "error", 2)
	id := dropIssueRecord(t, database, storedIssue(database, "lost"))

	position, finished := sweepBatch(t, database, nil, cleanupChunk-10)

	if events, _ := recordsOf(t, database, id); finished || events == 30 || events == 0 {
		t.Fatalf("finished %v, %d events left", finished, events)
	}

	for !finished {
		position, finished = sweepBatch(t, database, position, cleanupChunk-10)
	}

	if events, _ := recordsOf(t, database, id); events != 0 || storedEvents(database, "other") != 2 {
		t.Fatalf("%d events left, other keeps %d", events, storedEvents(database, "other"))
	}
}

// The step reads the marks of deleted issues, never the issues stored: of
// 3000 issues and one deleted, a batch takes that one and ends; a deletion
// that took everything leaves only its mark, which the step then drops.
func TestOrphanStepReadsOnlyDeletedIssues(t *testing.T) {
	database := openTest(t)
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))

	for index := range 3000 {
		writeEvents(t, database, fmt.Sprint("kept-", index), "error", 1)
	}

	writeEvents(t, database, "lost", "error", 5)
	lost := dropIssueRecord(t, database, storedIssue(database, "lost"))

	cursor := &cleanupCursor{always: true}
	finished := false

	err := database.update(func(writer *batchWriter) error {
		var err error

		cursor.batch = writer.batch
		finished, err = database.deleteOrphans(writer, cursor)

		return err
	})

	if err != nil {
		t.Fatal(err)
	}

	// The mark, then its 5 events.
	if !finished || cursor.records != 6 || cursor.passed != 0 {
		t.Fatalf("finished %v, %d records read, %d passed", finished, cursor.records, cursor.passed)
	}

	if events, _ := recordsOf(t, database, lost); events != 0 {
		t.Fatalf("%d events of the deleted issue left", events)
	}

	// A deletion by the store marks its issue too; the step drops the mark.
	if _, err := database.DeleteIssues(context.Background(), []string{storedIssue(database, "kept-1").ID}); err != nil {
		t.Fatal(err)
	}

	if marks, _, err := database.goneIssues.Primary().Count(database.db, 0); err != nil || marks != 1 {
		t.Fatalf("%d marks after a deletion, %v", marks, err)
	}

	if _, finished := sweepBatch(t, database, nil, 0); !finished {
		t.Fatal("the step did not end")
	}

	if marks, _, err := database.goneIssues.Primary().Count(database.db, 0); err != nil || marks != 0 {
		t.Fatalf("%d marks left, %v", marks, err)
	}
}

// Issues created while the step runs are never taken for missing: each
// batch checks the issue table under the write lock their writes take.
func TestOrphanStepSparesNewIssues(t *testing.T) {
	database := openTest(t)
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))

	done := make(chan struct{})

	go func() {
		defer close(done)

		for index := range 200 {
			writeEvents(t, database, fmt.Sprint("new-", index), "error", 2)
		}
	}()

	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}

		var position []byte

		for finished := false; !finished; {
			position, finished = sweepBatch(t, database, position, cleanupChunk-3)
		}
	}

	for index := range 200 {
		if events := storedEvents(database, fmt.Sprint("new-", index)); events != 2 {
			t.Fatalf("issue new-%d keeps %d of its 2 events", index, events)
		}
	}
}
