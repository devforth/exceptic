package database

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/kv"
	"github.com/devforth/exceptic/internal/storage/store"
)

func openTest(t *testing.T) *Store {
	t.Helper()

	database, err := OpenMemory()

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if !database.closed.Load() {
			checkCollections(t, database)
			_ = database.Close()
		}
	})

	return database
}

// checkCollections verifies the stored data (Store.Verify).
func checkCollections(t *testing.T, database *Store) {
	t.Helper()

	if problems, err := database.Verify(); err != nil || len(problems) > 0 {
		t.Errorf("verify: %v %v", problems, err)
	}
}

func saveEvent(t *testing.T, database *Store, fingerprint string, at time.Time) store.SaveResult {
	t.Helper()

	result, err := database.SaveEvent(context.Background(), store.NewEvent{
		ProjectID: 1, EventID: fmt.Sprintf("%032x", at.UnixNano()), Fingerprint: fingerprint, Title: "Error: " + fingerprint,
		Level: "error", Timestamp: at, ReceivedAt: at, Payload: []byte(`{}`), TraceID: "trace-" + fingerprint,
	})

	if err != nil {
		t.Fatal(err)
	}

	return result
}

func storedIssue(database *Store, fingerprint string) *issueRecord {
	return projectIssue(database, 1, fingerprint)
}

// An issue counts its stored events per day, not per event: with no limit
// on events, a busy issue stays small in memory and on disk.
func TestIssueStaysSmallWithManyEvents(t *testing.T) {
	database := openTest(t)
	start := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)

	for index := range 300 {
		saveEvent(t, database, "busy", start.Add(time.Duration(index)*time.Second))
	}

	issue := storedIssue(database, "busy")

	if issue.Stored != 300 || issue.EventCount != 300 || len(issue.EventDays) != 1 || issue.EventDays[0].Count != 300 {
		t.Fatalf("stored %d, count %d, days %v", issue.Stored, issue.EventCount, issue.EventDays)
	}
}

// "Any event in the range" for a range that covers a day in part reads the
// events; whole days need only the counts.
func TestIssueDateRange(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	morning := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)
	saveEvent(t, database, "morning", morning)
	saveEvent(t, database, "evening", morning.Add(12*time.Hour))

	day := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)

	for name, test := range map[string]struct {
		since, until time.Time
		want         int
	}{
		"the whole day":       {day, day.Add(24 * time.Hour), 2},
		"the morning":         {day, day.Add(12 * time.Hour), 1},
		"between the two":     {morning.Add(time.Hour), morning.Add(11 * time.Hour), 0},
		"the next day":        {day.Add(24 * time.Hour), day.Add(48 * time.Hour), 0},
		"from the evening on": {morning.Add(12 * time.Hour), time.Time{}, 1},
	} {
		count, _, err := database.CountIssues(ctx, store.IssueFilter{SeenSince: test.since, SeenUntil: test.until})

		if err != nil || count != test.want {
			t.Errorf("%s: %d issues (%v), want %d", name, count, err, test.want)
		}
	}
}

// The issue search also finds an issue by its ID, which notifications and agents name it by.
func TestIssueFoundByID(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	at := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)
	wanted := saveEvent(t, database, "wanted", at).IssueID
	saveEvent(t, database, "other", at.Add(time.Minute))

	for _, query := range []string{wanted, " " + strings.ToUpper(wanted) + " "} {
		issues, err := database.ListIssues(ctx, store.IssueFilter{Query: query})

		if err != nil || len(issues) != 1 || issues[0].ID != wanted {
			t.Errorf("%q: %+v %v", query, issues, err)
		}

		if count, _, err := database.CountIssues(ctx, store.IssueFilter{Query: query}); err != nil || count != 1 {
			t.Errorf("%q: count %d %v", query, count, err)
		}
	}
}

// An issue whose events the cleanup deleted stays listed for a range that
// holds its first or last seen time.
func TestIssueDateRangeWithoutEvents(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	first := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)
	saveEvent(t, database, "emptied", first)
	saveEvent(t, database, "emptied", first.Add(24*time.Hour))

	err := database.update(func(writer *batchWriter) error {
		_, _, err := writer.deleteIssueEvents(storedIssue(database, "emptied").ID, 0, func() bool { return true })

		return err
	})

	if err != nil {
		t.Fatal(err)
	}

	day := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)

	for name, test := range map[string]struct {
		since, until time.Time
		want         int
	}{
		"the first day":    {day, day.Add(24 * time.Hour), 1},
		"the last morning": {first.Add(23 * time.Hour), first.Add(25 * time.Hour), 1},
		"the day after":    {day.Add(48 * time.Hour), day.Add(72 * time.Hour), 0},
	} {
		count, _, err := database.CountIssues(ctx, store.IssueFilter{SeenSince: test.since, SeenUntil: test.until})

		if err != nil || count != test.want {
			t.Errorf("%s: %d issues (%v), want %d", name, count, err, test.want)
		}
	}
}

// Lists read newest first and continue before an id, as the API's cursors
// do; logs of every level are merged in order.
func TestListCursorsAndPages(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	start := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)

	for index := range 5 {
		saveEvent(t, database, "one", start.Add(time.Duration(index)*time.Minute))
	}

	issue := storedIssue(database, "one")
	first, _ := database.ListEvents(ctx, store.EventFilter{IssueID: issue.ID, Limit: 2})
	next, _ := database.ListEvents(ctx, store.EventFilter{IssueID: issue.ID, Limit: 10, BeforeID: first[1].ID})

	if len(first) != 2 || len(next) != 3 || !first[0].ReceivedAt.After(first[1].ReceivedAt) || next[0].ID >= first[1].ID {
		t.Fatalf("pages %v / %v", first, next)
	}

	if byTrace, _ := database.ListEvents(ctx, store.EventFilter{TraceID: "trace-one", Limit: 10}); len(byTrace) != 5 {
		t.Errorf("by trace: %d events", len(byTrace))
	}

	var logs []store.NewLog

	for index := range 7 {
		level := []string{"info", "error"}[index%2]
		logs = append(logs, store.NewLog{ProjectID: 1 + index%2, Timestamp: start, Level: level, Body: fmt.Sprintf("line %d", index)})
	}

	if err := database.SaveLogs(ctx, logs, 0); err != nil {
		t.Fatal(err)
	}

	listed, _ := database.ListLogs(ctx, store.LogFilter{Limit: 3, Offset: 2})
	page := listed.Logs
	following, _ := database.ListLogs(ctx, store.LogFilter{Limit: 10, BeforeID: page[2].ID})
	rest := following.Logs

	if len(page) != 3 || page[0].Body != "line 4" || len(rest) != 2 || rest[0].Body != "line 1" {
		t.Fatalf("logs %v / %v", page, rest)
	}

	if count, _ := database.CountLogs(ctx, store.LogFilter{ProjectIDs: []int{2}, Levels: []string{"error"}}); count.Count != 3 || count.More {
		t.Errorf("project 2 errors: %+v", count)
	}
}

// Deleting an issue removes its events, their index keys and its history;
// only the store's own bookkeeping is left.
func TestDeleteIssue(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	result := saveEvent(t, database, "gone", time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC))

	if size, err := database.DatabaseSize(ctx); err != nil || size <= 0 {
		t.Errorf("size %d %v", size, err)
	}

	if _, err := database.SetIssuesStatus(ctx, []string{result.IssueID}, store.StatusResolved, store.IgnoreBound{}, store.Actor{Source: store.SourceAPI}); err != nil {
		t.Fatal(err)
	}

	if history, _ := database.IssueStatusHistory(ctx, result.IssueID); len(history) != 1 {
		t.Fatalf("history %v", history)
	}

	if deleted, err := database.DeleteIssues(ctx, []string{result.IssueID, result.IssueID, "missing0"}); err != nil || deleted != 1 {
		t.Fatalf("deleted %d, %v", deleted, err)
	}

	for _, check := range []func() (int, error){
		func() (int, error) {
			count, _, err := database.events.Primary().Count(database.db, 0)
			return count, err
		},
		func() (int, error) {
			count, _, err := database.status.Primary().Count(database.db, 0)
			return count, err
		},
		func() (int, error) {
			count, _, err := database.issues.Primary().Count(database.db, 0)
			return count, err
		},
	} {
		if count, err := check(); err != nil || count != 0 {
			t.Errorf("left after the delete: %d (%v)", count, err)
		}
	}

	if counters := database.db.Counters(); len(counters) != 0 {
		t.Errorf("counters left: %v", counters)
	}

	if _, err := database.GetIssue(ctx, result.IssueID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("issue: %v", err)
	}

	checkCollections(t, database)

	if err := database.Close(); err != nil || database.Close() != nil {
		t.Error("a second close fails")
	}
}

// A resolved issue reopens only for an event received after the resolve: one
// that waited in the inbox meanwhile only counts.
func TestEventBeforeResolveDoesNotReopen(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	resolvedAt := time.Date(2026, 11, 10, 8, 10, 0, 0, time.UTC)
	result := saveEvent(t, database, "fixed", resolvedAt.Add(-10*time.Minute))
	database.SetClock(func() time.Time { return resolvedAt })

	if _, err := database.SetIssuesStatus(ctx, []string{result.IssueID}, store.StatusResolved, store.IgnoreBound{}, store.Actor{Source: store.SourceAPI}); err != nil {
		t.Fatal(err)
	}

	if saveEvent(t, database, "fixed", resolvedAt.Add(-5*time.Minute)).Regression || storedIssue(database, "fixed").Status != store.StatusResolved {
		t.Fatal("an event received before the resolve reopened the issue")
	}

	if !saveEvent(t, database, "fixed", resolvedAt.Add(time.Minute)).Regression || storedIssue(database, "fixed").Status != store.StatusUnresolved {
		t.Fatal("an event received after the resolve did not reopen the issue")
	}
}

// Verify finds broken index keys in any collection, and events of no issue.
func TestVerifyFindsWhatIsLeft(t *testing.T) {
	ctx := context.Background()
	database, err := OpenMemory()

	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = database.Close() }()

	if err := database.EnqueueOutbox(ctx, []string{"conn0001"}, []int{1}, "notification", []byte(`{}`), time.Now()); err != nil {
		t.Fatal(err)
	}

	result := saveEvent(t, database, "orphan", time.Now())

	if _, err := database.SetIssuesStatus(ctx, []string{result.IssueID}, store.StatusResolved, store.IgnoreBound{}, store.Actor{}); err != nil {
		t.Fatal(err)
	}

	if problems, err := database.Verify(); err != nil || len(problems) > 0 {
		t.Fatalf("before: %v %v", problems, err)
	}

	// The message's record goes, its index keys stay; the issue's record goes, its events and status changes stay.
	messages, _ := database.ListOutbox(ctx, store.OutboxFilter{})

	if err := database.db.Update(true, func(batch *kv.Batch) error {
		batch.Delete(append([]byte("outbox/"), sequenceKey(uint64(messages[0].ID))...))

		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := database.db.Update(true, func(batch *kv.Batch) error {
		_, err := database.issues.DeleteKey(batch, kv.K(kv.Text(result.IssueID)))

		return err
	}); err != nil {
		t.Fatal(err)
	}

	problems, err := database.Verify()
	found := strings.Join(problems, "\n")

	if err != nil || !strings.Contains(found, "outbox.pending key") || !strings.Contains(found, "1 events stored, 0 of them belong to an issue") ||
		!strings.Contains(found, "of missing issue "+result.IssueID) {
		t.Fatalf("problems: %v %v", problems, err)
	}
}

// cancelAfterFirst lets one batch run, then reports the context cancelled.
type cancelAfterFirst struct {
	context.Context
	checks int
}

func (ctx *cancelAfterFirst) Err() error {
	ctx.checks++

	if ctx.checks > 1 {
		return context.Canceled
	}

	return nil
}

// An issue with more events than one batch holds is deleted over several
// batches, its record in the last one.
func TestDeleteLargeIssueInBatches(t *testing.T) {
	database := openTest(t)
	clockAt(database, time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC))
	writeEvents(t, database, "large", "error", cleanupChunk+10)
	issueID := storedIssue(database, "large").ID

	deleted, err := database.DeleteIssues(&cancelAfterFirst{Context: context.Background()}, []string{issueID})

	if !errors.Is(err, context.Canceled) || deleted != 0 {
		t.Fatalf("after one batch: deleted %d, %v", deleted, err)
	}

	if left := storedEvents(database, "large"); left != 10 {
		t.Errorf("%d events left after one batch, want 10", left)
	}

	if deleted, err := database.DeleteIssues(context.Background(), []string{issueID}); err != nil || deleted != 1 {
		t.Fatalf("deleted %d, %v", deleted, err)
	}

	if storedIssue(database, "large") != nil {
		t.Error("issue left")
	}
}

// Ping reads the database, so /health fails once it cannot.
func TestPing(t *testing.T) {
	database := openTest(t)

	if err := database.Ping(context.Background()); err != nil {
		t.Fatalf("open store: %v", err)
	}

	if err := database.Close(); err != nil {
		t.Fatal(err)
	}

	if err := database.Ping(context.Background()); err == nil {
		t.Error("a closed store answers the ping")
	}
}

// Logs of a message logged over and over keep their newest copies, also
// when one batch adds more than that.
func TestRepeatedMessages(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	at := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)
	repeat := func(from, to int) []store.NewLog {
		var logs []store.NewLog

		for index := from; index < to; index++ {
			logs = append(logs, store.NewLog{ProjectID: 1, Timestamp: at, Level: "warn", Body: fmt.Sprintf("retry %d", index), Fingerprint: "retry"})
		}

		return logs
	}

	for _, batch := range [][]store.NewLog{repeat(0, 3), repeat(3, 12)} {
		if err := database.SaveLogs(ctx, batch, 4); err != nil {
			t.Fatal(err)
		}
	}

	page, err := database.ListLogs(ctx, store.LogFilter{})
	logs := page.Logs

	if err != nil || len(logs) != 4 || logs[0].Body != "retry 11" || logs[3].Body != "retry 8" {
		t.Fatalf("kept %v (%v)", logs, err)
	}
}

// A dated log list reads only the records received around the range: the
// time marks bound the scan, and the result is the same.
func TestLogDatesUseTimeMarks(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	start := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)

	// Three batches received hours apart, each marked by the writer.
	for index, at := range []time.Time{start, start.Add(3 * time.Hour), start.Add(6 * time.Hour)} {
		database.SetClock(func() time.Time { return at })

		if err := database.SaveLogs(ctx, []store.NewLog{{ProjectID: 1, Timestamp: at, Level: "info", Body: fmt.Sprintf("batch %d", index)}}, 0); err != nil {
			t.Fatal(err)
		}
	}

	bodies := func(filter store.LogFilter) []string {
		t.Helper()

		page, err := database.ListLogs(ctx, filter)

		if err != nil {
			t.Fatal(err)
		}

		var result []string

		for _, record := range page.Logs {
			result = append(result, record.Body)
		}

		return result
	}

	if got := bodies(store.LogFilter{Since: start.Add(2 * time.Hour), Until: start.Add(4 * time.Hour)}); len(got) != 1 || got[0] != "batch 1" {
		t.Errorf("middle: %v", got)
	}

	if got := bodies(store.LogFilter{Until: start.Add(time.Hour)}); len(got) != 1 || got[0] != "batch 0" {
		t.Errorf("until: %v", got)
	}

	if got := bodies(store.LogFilter{Since: start.Add(5 * time.Hour)}); len(got) != 1 || got[0] != "batch 2" {
		t.Errorf("since: %v", got)
	}

	if got := bodies(store.LogFilter{Since: time.Unix(0, 0).UTC()}); len(got) != 3 {
		t.Errorf("since 1970: %v", got)
	}

	// The bounds: since the middle, the scan stops before batch 0; until
	// the first hour, it starts after batch 0.
	stop := database.sequenceAt(start.Add(2*time.Hour - markSlack))
	end := database.sequenceAfter(start.Add(time.Hour + markSlack))

	if stop == 0 || end == 0 || stop >= end {
		t.Errorf("marks: stop %d, end %d", stop, end)
	}
}

// The inbox keeps an envelope until the batch that stores its data deletes
// it, and its size follows.
func TestInbox(t *testing.T) {
	database := openTest(t)
	received := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)
	first, err := database.Append(1, received, []byte("one"))

	if err != nil {
		t.Fatal(err)
	}

	second, _ := database.Append(2, received, []byte("two"))

	if database.InboxBytes() != int64(first.Size+second.Size) {
		t.Errorf("inbox bytes %d", database.InboxBytes())
	}

	if taken := database.TakeInbox(10); len(taken) != 2 || taken[0] != first || taken[1] != second {
		t.Fatalf("taken %+v, want both in arrival order", taken)
	}

	if again := database.TakeInbox(10); len(again) != 0 {
		t.Fatalf("taken again %+v", again)
	}

	if body, found, err := database.InboxBody(second.Sequence); err != nil || !found || string(body) != "two" {
		t.Fatalf("body %q %v %v", body, found, err)
	}

	if database.InboxBytesOf(1) != int64(first.Size) || database.InboxBytesOf(2) != int64(second.Size) {
		t.Errorf("inbox bytes per project %d, %d", database.InboxBytesOf(1), database.InboxBytesOf(2))
	}

	if _, err := database.Write([]Envelope{{Sequence: first.Sequence, InboxSize: first.Size, InboxProject: 1}}); err != nil {
		t.Fatal(err)
	}

	if _, waiting, _ := database.InboxBody(first.Sequence); waiting || database.InboxBytes() != int64(second.Size) {
		t.Errorf("stored entry still waiting: %v, %d bytes", waiting, database.InboxBytes())
	}

	if database.InboxBytesOf(1) != 0 || database.InboxBytesOf(2) != int64(second.Size) {
		t.Errorf("inbox bytes per project after a write %d, %d", database.InboxBytesOf(1), database.InboxBytesOf(2))
	}
}

// What does not fit in memory goes to the inbox collection, counted apart
// and for its project, read by Pending and stored like the rest.
func TestInboxSpillsToDisk(t *testing.T) {
	database := openTest(t)
	limit := InboxLimit{Total: 0, Disk: 1 << 20, Own: math.MaxInt64, SharedFrom: math.MaxInt64}
	first, err := database.AppendWithin(1, scenarioNow, []byte("one"), limit)

	if err != nil {
		t.Fatal(err)
	}

	second, err := database.AppendWithin(1, scenarioNow, []byte("two"), limit)

	if err != nil {
		t.Fatal(err)
	}

	if database.MemoryInboxBytes() != int64(first.Size) || database.DiskInboxBytes() != int64(second.Size) || database.InboxBytesOf(1) != int64(first.Size+second.Size) {
		t.Fatalf("memory %d, disk %d, project %d", database.MemoryInboxBytes(), database.DiskInboxBytes(), database.InboxBytesOf(1))
	}

	if pending, err := database.Pending(0, 10); err != nil || len(pending) != 1 || pending[0].Sequence != second.Sequence {
		t.Fatalf("pending %+v %v", pending, err)
	}

	if body, found, err := database.InboxBody(second.Sequence); err != nil || !found || string(body) != "two" {
		t.Fatalf("body on disk %q %v %v", body, found, err)
	}

	_, err = database.Write([]Envelope{
		{Sequence: first.Sequence, InboxSize: first.Size, InboxProject: 1},
		{Sequence: second.Sequence, InboxSize: second.Size, InboxProject: 1},
	})

	if err != nil {
		t.Fatal(err)
	}

	if database.InboxBytes() != 0 || database.InboxBytesOf(1) != 0 {
		t.Errorf("after the write: inbox %d, project %d", database.InboxBytes(), database.InboxBytesOf(1))
	}

	if pending, _ := database.Pending(0, 10); len(pending) != 0 {
		t.Errorf("the disk entry is left: %+v", pending)
	}
}

// While a compaction holds ingest's writes nothing goes to disk: new files would make it go on.
func TestNoSpillWhileHeld(t *testing.T) {
	database := openTest(t)
	limit := InboxLimit{Total: 0, Disk: 1 << 20, Own: math.MaxInt64, SharedFrom: math.MaxInt64}

	if _, err := database.AppendWithin(1, scenarioNow, []byte("one"), limit); err != nil {
		t.Fatal(err)
	}

	release := database.HoldIngest()

	if _, err := database.AppendWithin(1, scenarioNow, []byte("two"), limit); !errors.Is(err, ErrInboxFull) {
		t.Errorf("held: %v, want ErrInboxFull", err)
	}

	release()

	if _, err := database.AppendWithin(1, scenarioNow, []byte("two"), limit); err != nil {
		t.Errorf("after the hold: %v", err)
	}
}

// At a stop the entries not taken yet go to disk; those taken stay to be stored.
func TestSpillInbox(t *testing.T) {
	database := openTest(t)

	var entries []InboxEntry

	for _, body := range []string{"one", "two", "three"} {
		entry, err := database.Append(1, scenarioNow, []byte(body))

		if err != nil {
			t.Fatal(err)
		}

		entries = append(entries, entry)
	}

	taken := database.TakeInbox(1)

	onDisk := InboxSize([]byte("two")) + InboxSize([]byte("three"))

	if spilled, err := database.SpillInbox(); err != nil || spilled != onDisk {
		t.Fatalf("spilled %d %v", spilled, err)
	}

	if database.MemoryInboxBytes() != int64(taken[0].Size) || database.DiskInboxBytes() != onDisk || database.InboxBytesOf(1) != int64(taken[0].Size)+onDisk {
		t.Errorf("memory %d, disk %d", database.MemoryInboxBytes(), database.DiskInboxBytes())
	}

	if body, found, _ := database.InboxBody(entries[2].Sequence); !found || string(body) != "three" {
		t.Errorf("spilled body %q %v", body, found)
	}
}

// Entries taken and not handed out go back to the front, in their order.
func TestReturnInbox(t *testing.T) {
	database := openTest(t)

	for _, body := range []string{"one", "two", "three"} {
		if _, err := database.Append(1, scenarioNow, []byte(body)); err != nil {
			t.Fatal(err)
		}
	}

	taken := database.TakeInbox(2)
	database.ReturnInbox(taken[1:])

	if again := database.TakeInbox(3); len(again) != 2 || again[0] != taken[1] {
		t.Errorf("taken again %+v, want %+v first", again, taken[1])
	}
}

// Concurrent appends of one project are checked and counted under one lock:
// none passes on a count another has already raised.
// A project's share holds only once the inbox holds SharedFrom.
func TestSharesHoldFromSharedFrom(t *testing.T) {
	database := openTest(t)
	body := []byte("envelope")
	size := MemorySize(body)
	limit := InboxLimit{Total: math.MaxInt64, Own: size, SharedFrom: 3 * size}

	for count := range 3 {
		if _, err := database.AppendWithin(1, time.Now(), body, limit); err != nil {
			t.Fatalf("envelope %d below SharedFrom: %v", count+1, err)
		}
	}

	if _, err := database.AppendWithin(1, time.Now(), body, limit); !errors.Is(err, ErrOverShare) {
		t.Errorf("from SharedFrom: %v, want ErrOverShare", err)
	}
}

func TestAppendWithinHoldsTheShare(t *testing.T) {
	database := openTest(t)
	body := []byte("envelope")
	size := MemorySize(body)
	limit := InboxLimit{Total: math.MaxInt64, Own: 5 * size}

	var (
		group    sync.WaitGroup
		accepted atomic.Int64
	)

	for range 50 {
		group.Add(1)

		go func() {
			defer group.Done()

			_, err := database.AppendWithin(1, time.Now(), body, limit)

			switch {
			case err == nil:
				accepted.Add(1)
			case !errors.Is(err, ErrOverShare):
				t.Error(err)
			}
		}()
	}

	group.Wait()

	if accepted.Load() != 5 || database.InboxBytesOf(1) != 5*size {
		t.Errorf("accepted %d, %d bytes; want 5, %d", accepted.Load(), database.InboxBytesOf(1), 5*size)
	}

	if _, err := database.AppendWithin(2, time.Now(), body, InboxLimit{Total: 5 * size, Own: math.MaxInt64}); err != nil {
		t.Errorf("another project at the limit: %v", err)
	}

	if _, err := database.AppendWithin(3, time.Now(), body, InboxLimit{Total: 5 * size, Own: math.MaxInt64}); !errors.Is(err, ErrInboxFull) || database.InboxBytesOf(3) != 0 {
		t.Errorf("over the inbox: %v, %d bytes counted", err, database.InboxBytesOf(3))
	}
}

// Entries in the inbox collection (memory's overflow or a stop's spill) count at a restart, per project and on disk only.
func TestInboxBytesPerProjectAfterARestart(t *testing.T) {
	dir := t.TempDir()
	database := openOnDisk(t, dir)
	received := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)
	first, _ := database.appendOnDisk(1, received, []byte("one"))
	second, _ := database.appendOnDisk(2, received, []byte("second"))
	third, err := database.appendOnDisk(2, received, []byte("third"))

	if err != nil {
		t.Fatal(err)
	}

	if err := database.Close(); err != nil {
		t.Fatal(err)
	}

	database = openOnDisk(t, dir)

	if database.InboxBytes() != int64(first.Size+second.Size+third.Size) || database.MemoryInboxBytes() != 0 {
		t.Errorf("inbox bytes %d, in memory %d", database.InboxBytes(), database.MemoryInboxBytes())
	}

	if database.InboxBytesOf(1) != int64(first.Size) || database.InboxBytesOf(2) != int64(second.Size+third.Size) {
		t.Errorf("per project %d and %d, want %d and %d", database.InboxBytesOf(1), database.InboxBytesOf(2), first.Size, second.Size+third.Size)
	}
}

// A new DSN key clears the project's first contact: the next request with it connects it again.
func TestRotatedKeyClearsTheContact(t *testing.T) {
	database := openTest(t)
	now := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)

	if err := database.AddProjects(context.Background(), now, store.Project{ID: 1, Name: "backend", PublicKey: "0123456789abcdef0123456789abcdef"}); err != nil {
		t.Fatal(err)
	}

	if _, err := database.MarkContact(1, "0123456789abcdef0123456789abcdef", now); err != nil {
		t.Fatal(err)
	}

	if err := database.RotateProjectKey(context.Background(), 1, "fedcba9876543210fedcba9876543210", now); err != nil {
		t.Fatal(err)
	}

	if _, connected := database.FirstContact(1); connected {
		t.Error("connected after the key was replaced")
	}

	// A request that came with the old key, done after the reset, connects nothing.
	if written, err := database.MarkContact(1, "0123456789abcdef0123456789abcdef", now.Add(time.Minute)); err != nil || written {
		t.Errorf("contact with the old key written %v, %v", written, err)
	}

	if written, err := database.MarkContact(1, "fedcba9876543210fedcba9876543210", now.Add(time.Minute)); err != nil || !written {
		t.Errorf("contact with the new key written %v, %v", written, err)
	}
}

// Reading a body allocates it once (the engine's copy), not again for the decode.
func TestInboxBodyCopiedOnce(t *testing.T) {
	database := openTest(t)
	body := bytes.Repeat([]byte("x"), 4<<20)
	entry, err := database.Append(1, time.Now(), body)

	if err != nil {
		t.Fatal(err)
	}

	var before, after runtime.MemStats

	runtime.ReadMemStats(&before)

	read, found, err := database.InboxBody(entry.Sequence)

	runtime.ReadMemStats(&after)

	if err != nil || !found || !bytes.Equal(read, body) {
		t.Fatalf("body of %d bytes, found %v, %v", len(read), found, err)
	}

	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > uint64(len(body))*3/2 {
		t.Errorf("allocated %d bytes for a body of %d", allocated, len(body))
	}
}

// A project's "no level" stays apart from "the defaults" (nil) once stored.
func TestProjectKeepsNoLevels(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)

	var none []string

	id, err := database.CreateProject(ctx, store.Project{Name: "api", PublicKey: "0123456789abcdef", LogLevels: &none}, time.Now(), "")

	if err != nil {
		t.Fatal(err)
	}

	project, err := database.GetProject(ctx, id)

	if err != nil || project.LogLevels == nil || len(*project.LogLevels) != 0 {
		t.Fatalf("stored levels: %v (%v)", project.LogLevels, err)
	}

	if id < firstProjectID || id >= firstProjectID+projectIDRange {
		t.Fatalf("id %d is not 8 digits", id)
	}
}

// A database of another format, or one from before the format was recorded, is refused at start.
func TestFormatIsChecked(t *testing.T) {
	dir := t.TempDir()

	for _, test := range []struct {
		change  func(batch *kv.Batch, key kv.Key)
		refusal string
	}{
		{func(*kv.Batch, kv.Key) {}, ""},
		{func(batch *kv.Batch, key kv.Key) { batch.Put(key, []byte("0")) }, "another format: 0"},
		{func(batch *kv.Batch, key kv.Key) { batch.Delete(key) }, "development version"},
	} {
		database, err := Open(dir)

		if err != nil {
			t.Fatal(err)
		}

		writeLogs(t, database, "info", 1, "line")

		if err := database.db.Update(true, func(batch *kv.Batch) error { test.change(batch, kv.Key("format/")); return nil }); err != nil {
			t.Fatal(err)
		}

		_ = database.Close()
		reopened, err := Open(dir)

		if test.refusal == "" && err != nil || test.refusal != "" && (err == nil || !strings.Contains(err.Error(), test.refusal)) {
			t.Fatalf("reopen: %v, want %q", err, test.refusal)
		}

		if err == nil {
			_ = reopened.Close()
		}

		if err := database.db.Update(true, func(batch *kv.Batch) error { batch.Put(kv.Key("format/"), []byte(storeFormat)); return nil }); err == nil {
			t.Fatal("a closed database accepted a write")
		}

		dir = t.TempDir()
	}
}

// Counts stop one past the limit, by keys or by records alike.
func TestLogCountStopsAtTheLimit(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	limit := store.LogCountLimit
	store.LogCountLimit = 5

	t.Cleanup(func() { store.LogCountLimit = limit })
	writeLogs(t, database, "error", 4, "error")
	writeLogs(t, database, "info", 3, "info")

	for _, test := range []struct {
		filter store.LogFilter
		count  int
		more   bool
	}{
		{store.LogFilter{}, 5, true},
		{store.LogFilter{Levels: []string{"error"}}, 4, false},
		{store.LogFilter{Query: "INFO"}, 3, false},
		{store.LogFilter{ProjectIDs: []int{1, 2}}, 5, true},
	} {
		if count, err := database.CountLogs(ctx, test.filter); err != nil || count.Count != test.count || count.More != test.more {
			t.Errorf("%+v: %+v %v, want %d %v", test.filter, count, err, test.count, test.more)
		}
	}
}

// The search finds the same lines whether the stored bytes can be searched
// first or, for characters JSON escapes, only the decoded line.
func TestLogSearch(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)

	if err := database.SaveLogs(ctx, []store.NewLog{
		{ProjectID: 1, Timestamp: database.now(), Level: "info", Body: `GET /users <id> & "quoted" C:\temp`},
		{ProjectID: 1, Timestamp: database.now(), Level: "info", Body: "nothing here"},
	}, 0); err != nil {
		t.Fatal(err)
	}

	for query, want := range map[string]int{"get /USERS": 1, `"quoted"`: 1, "<id> &": 1, `C:\temp`: 1, "here": 1, "absent": 0, "level": 0} {
		if page, err := database.ListLogs(ctx, store.LogFilter{Query: query}); err != nil || len(page.Logs) != want {
			t.Errorf("%q: %d logs, want %d (%v)", query, len(page.Logs), want, err)
		}
	}

	// A search whose request has ended stops.
	ended, cancel := context.WithCancel(ctx)
	cancel()

	if page, err := database.ListLogs(ended, store.LogFilter{Query: "absent"}); len(page.Logs) != 0 || !errors.Is(err, context.Canceled) {
		t.Errorf("ended search: %d logs, %v", len(page.Logs), err)
	}

	if _, err := database.CountLogs(ended, store.LogFilter{Query: "absent"}); !errors.Is(err, context.Canceled) {
		t.Errorf("ended count: %v", err)
	}
}

// An outbox message keeps its payload as it was; an event that an earlier
// version stored after it is ignored.
func TestOutboxPayloads(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	now := time.Now()

	for _, payload := range []string{`{"Title":"boom"}`, `{"Count":3}`} {
		if err := database.EnqueueOutbox(ctx, []string{"conn0001"}, []int{1}, "notification", []byte(payload), now); err != nil {
			t.Fatal(err)
		}
	}

	due, err := database.DueOutbox(ctx, "conn0001", now, 10)

	if err != nil || len(due) != 2 || string(due[0].Payload) != `{"Title":"boom"}` || string(due[1].Payload) != `{"Count":3}` {
		t.Fatalf("due: %+v, %v", due, err)
	}

	encoded, err := encodeOutbox(store.OutboxRecord{OutboxMessage: store.OutboxMessage{Payload: []byte(`{"Title":"boom"}`)}})

	if err != nil {
		t.Fatal(err)
	}

	if message, err := decodeOutbox(append(encoded, `{"exception":{}}`...)); err != nil || string(message.Payload) != `{"Title":"boom"}` {
		t.Fatalf("earlier record: %q, %v", message.Payload, err)
	}

	if count, err := database.CountOutbox(ctx, store.OutboxFilter{Status: store.OutboxPending}); err != nil || count != 2 {
		t.Fatalf("pending: %d, %v", count, err)
	}
}

// Deleting a project removes its issues, events and logs, in several batches,
// and its place in connections; the other projects keep theirs.
func TestDeleteProject(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)

	for _, project := range []store.Project{{ID: 1, Name: "backend", PublicKey: "0123456789abcdef"}, {ID: 2, Name: "frontend", PublicKey: "abcdef0123456789"}} {
		if err := database.AddProjects(ctx, time.Now(), project); err != nil {
			t.Fatal(err)
		}
	}

	writeLogs(t, database, "info", 2*deleteChunk+10, "line") // projects 1 and 2 by turns

	for _, project := range []int{1, 2} {
		for index := range 3 {
			if _, err := database.SaveEvent(ctx, store.NewEvent{ProjectID: project, EventID: fmt.Sprintf("%d-%d", project, index), Fingerprint: fmt.Sprint(index),
				Title: "Error", Level: "error", Timestamp: time.Now(), ReceivedAt: time.Now(), Payload: []byte(`{}`)}); err != nil {
				t.Fatal(err)
			}
		}
	}

	destination, _ := database.CreateDestination(ctx, store.Destination{Type: "slack", Verified: true}, time.Now())
	connection, err := database.CreateConnection(ctx, store.Connection{Name: "Ops", DestinationID: destination, ProjectIDs: []int{1, 2}, Active: true}, time.Now())

	if err != nil {
		t.Fatal(err)
	}

	backendOnly, err := database.CreateConnection(ctx, store.Connection{Name: "Backend", DestinationID: destination, ProjectIDs: []int{1}, Active: true}, time.Now())

	if err != nil {
		t.Fatal(err)
	}

	if err := database.DeleteProject(ctx, 1); err != nil {
		t.Fatal(err)
	}

	// From the delete on, nothing more of it is stored.
	if _, err := database.SaveEvent(ctx, store.NewEvent{ProjectID: 1, EventID: "late", Fingerprint: "late",
		Title: "Error", Level: "error", Timestamp: time.Now(), ReceivedAt: time.Now(), Payload: []byte(`{}`)}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("event of a deleted project: %v", err)
	}

	if err := database.SaveLogs(ctx, []store.NewLog{{ProjectID: 1, Level: "info", Body: "late", Timestamp: time.Now()}}, 0); err != nil {
		t.Fatal(err)
	}

	// A purge stopped early goes on at the next call.
	stopped, cancel := context.WithCancel(ctx)
	cancel()

	if err := purgeDeleted(stopped, database); !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped purge: %v", err)
	}

	if issues, _, _ := database.CountIssues(ctx, store.IssueFilter{ProjectIDs: []int{1}}); issues != 3 {
		t.Fatalf("a stopped purge deleted %d of 3 issues", 3-issues)
	}

	if logs := countLogs(t, database, store.LogFilter{ProjectIDs: []int{1}}); logs != deleteChunk+5 {
		t.Fatalf("project 1 has %d logs, want %d: a late one stored or a stopped purge deleted some", logs, deleteChunk+5)
	}

	if err := purgeDeleted(ctx, database); err != nil {
		t.Fatal(err)
	}

	if purges, _ := database.purges.Primary().All(database.db); len(purges) != 0 {
		t.Fatalf("purges left: %v", purges)
	}

	for project, want := range map[int]int{1: 0, 2: deleteChunk + 5} {
		if logs := countLogs(t, database, store.LogFilter{ProjectIDs: []int{project}}); logs != want {
			t.Errorf("project %d keeps %d logs, want %d", project, logs, want)
		}

		if issues, _, _ := database.CountIssues(ctx, store.IssueFilter{ProjectIDs: []int{project}}); issues != map[int]int{1: 0, 2: 3}[project] {
			t.Errorf("project %d keeps %d issues", project, issues)
		}
	}

	if saved, _ := database.GetConnection(ctx, connection); !slices.Equal(saved.ProjectIDs, []int{2}) || !saved.Active {
		t.Errorf("connection projects: %v, active %v", saved.ProjectIDs, saved.Active)
	}

	// Left without projects it matches nothing, so it is shown off.
	if saved, _ := database.GetConnection(ctx, backendOnly); len(saved.ProjectIDs) != 0 || saved.Active {
		t.Errorf("connection of the deleted project only: %v, active %v", saved.ProjectIDs, saved.Active)
	}
}

// Deleting a connection deletes a chat's destination with its secret and
// keeps a confirmed email address.
func TestDeleteConnectionDestination(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	now := time.Now()

	for _, destination := range []store.Destination{
		{Type: config.ChannelTelegram, Secret: "sealed-token", Verified: true},
		{Type: config.ChannelEmail, Address: "ops@example.com", Verified: true},
	} {
		id, err := database.CreateDestination(ctx, destination, now)

		if err != nil {
			t.Fatal(err)
		}

		connection, err := database.CreateConnection(ctx, store.Connection{Name: destination.Type, DestinationID: id, AllProjects: true, Active: true}, now)

		if err != nil {
			t.Fatal(err)
		}

		if err := database.DeleteConnection(ctx, connection); err != nil {
			t.Fatal(err)
		}

		_, err = database.GetDestination(ctx, id)

		if kept := err == nil; kept != (destination.Type == config.ChannelEmail) {
			t.Errorf("%s destination kept: %v (%v)", destination.Type, kept, err)
		}
	}
}

// A purge that deleted nothing compacts nothing (one over a whole database takes minutes).
func TestPurgeCompactsOnlyWhatItDeleted(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)

	if err := database.AddProjects(ctx, time.Now(), store.Project{ID: 1, Name: "empty", PublicKey: "0123456789abcdef"},
		store.Project{ID: 2, Name: "worker", PublicKey: "abcdef0123456789"}); err != nil {
		t.Fatal(err)
	}

	if err := database.SaveLogs(ctx, []store.NewLog{{ProjectID: 2, Level: "info", Body: "line", Timestamp: time.Now()}}, 0); err != nil {
		t.Fatal(err)
	}

	compactions := 0
	database.compactFault = func() error {
		compactions++

		return nil
	}

	for _, project := range []struct {
		id      int
		compact bool
	}{{1, false}, {2, true}} {
		if err := database.DeleteProject(ctx, project.id); err != nil {
			t.Fatal(err)
		}

		before := compactions

		if err := purgeDeleted(ctx, database); err != nil {
			t.Fatal(err)
		}

		if compacted := compactions > before; compacted != project.compact {
			t.Errorf("purge of project %d compacted: %v, want %v", project.id, compacted, project.compact)
		}
	}
}

// A project deleted before a restart stays deleted for ingest and its data
// goes at the next purge; ids past 32 bits never reach a stored project.
func TestDeleteProjectAcrossRestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	database, err := Open(dir)

	if err != nil {
		t.Fatal(err)
	}

	if err := database.AddProjects(ctx, time.Now(), store.Project{ID: 1, Name: "backend", PublicKey: "0123456789abcdef"}); err != nil {
		t.Fatal(err)
	}

	if _, err := database.GetProject(ctx, 1<<32+1); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("project 2^32+1: %v, want not found", err)
	}

	event := store.NewEvent{ProjectID: 1, EventID: "first", Fingerprint: "first", Title: "Error", Level: "error",
		Timestamp: time.Now(), ReceivedAt: time.Now(), Payload: []byte(`{}`)}

	if _, err := database.SaveEvent(ctx, event); err != nil {
		t.Fatal(err)
	}

	if err := database.DeleteProject(ctx, 1); err != nil {
		t.Fatal(err)
	}

	if err := database.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(dir)

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = reopened.Close() })

	event.EventID, event.Fingerprint = "late", "late"

	if _, err := reopened.SaveEvent(ctx, event); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("event of a deleted project after a restart: %v", err)
	}

	if err := purgeDeleted(ctx, reopened); err != nil {
		t.Fatal(err)
	}

	if issues, _, _ := reopened.CountIssues(ctx, store.IssueFilter{}); issues != 0 {
		t.Fatalf("%d issues of the deleted project left", issues)
	}
}

// Pages kept as the issues go match pages of a full sort, for every order.
func TestIssuePagesMatchAFullSort(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	start := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)

	for index := range 60 {
		at := start.Add(time.Duration(index%7) * time.Minute) // ties, broken by id

		if _, err := database.SaveEvent(ctx, store.NewEvent{ProjectID: 1 + index%2, EventID: fmt.Sprint(index), Fingerprint: fmt.Sprint(index % 30),
			Title: "Error", Level: "error", Timestamp: at, ReceivedAt: at, Payload: []byte(`{}`)}); err != nil {
			t.Fatal(err)
		}
	}

	for _, sort := range store.IssueSorts {
		all, err := database.ListIssues(ctx, store.IssueFilter{Sort: sort, Offset: store.LogCountLimit + 1})

		if err != nil || len(all) != 0 {
			t.Fatalf("%s: %d issues past the end, %v", sort, len(all), err)
		}

		everything, _ := database.ListIssues(ctx, store.IssueFilter{Sort: sort})

		for offset := 0; offset < 30; offset += 7 {
			page, _ := database.ListIssues(ctx, store.IssueFilter{Sort: sort, Offset: offset, Limit: 7})
			want := everything[offset:min(offset+7, len(everything))]

			if !slices.EqualFunc(page, want, func(a, b store.Issue) bool { return a.ID == b.ID }) {
				t.Errorf("%s from %d: got %v, want %v", sort, offset, page, want)
			}
		}
	}
}

// sendCapped writes count events of one fingerprint received at once, each
// in its own envelope under the cap, and returns their results.
func sendCapped(t *testing.T, database *Store, limit int) func(fingerprint string, at time.Time, count int) []store.SaveResult {
	t.Helper()

	sent := 0

	return func(fingerprint string, at time.Time, count int) []store.SaveResult {
		var envelopes []Envelope

		for range count {
			sent++
			envelopes = append(envelopes, Envelope{EventsPerIssue: limit, Events: []store.NewEvent{{
				ProjectID: 1, EventID: fmt.Sprintf("%032x", sent), Fingerprint: fingerprint, Title: "Error: " + fingerprint,
				Level: "error", Timestamp: at, ReceivedAt: at, Payload: []byte(`{}`),
			}}})
		}

		results, err := database.Write(envelopes)

		if err != nil {
			t.Fatal(err)
		}

		var flat []store.SaveResult

		for _, result := range results {
			flat = append(flat, result...)
		}

		return flat
	}
}

// An issue stores at most EventsPerIssue events a minute of receive time;
// the others only count. A new issue, another issue and a regression are
// always stored.
func TestEventsPerIssueCap(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	start := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)
	send := sendCapped(t, database, 3)
	storedEvents := func(fingerprint string) int {
		count, _, err := database.events.Primary(kv.Text(storedIssue(database, fingerprint).ID)).Count(database.db, 0)

		if err != nil {
			t.Fatal(err)
		}

		return count
	}

	results := send("loop", start, 5)
	results = append(results, send("loop", start.Add(30*time.Second), 5)...)

	if !results[0].NewIssue || results[2].NotStored || !results[3].NotStored || !results[9].NotStored {
		t.Fatalf("results %+v", results)
	}

	issue := storedIssue(database, "loop")

	if stored := storedEvents("loop"); stored != 3 || issue.EventCount != 10 || issue.NotStored != 7 || !issue.LastSeen.Equal(start.Add(30*time.Second)) {
		t.Fatalf("stored %d, count %d, not stored %d, last seen %v", stored, issue.EventCount, issue.NotStored, issue.LastSeen)
	}

	if other := send("other", start.Add(40*time.Second), 1); other[0].NotStored || !other[0].NewIssue {
		t.Fatalf("another issue in the same minute: %+v", other)
	}

	database.SetClock(func() time.Time { return start.Add(45 * time.Second) })

	if _, err := database.SetIssuesStatus(ctx, []string{issue.ID}, store.StatusResolved, store.IgnoreBound{}, store.Actor{Source: store.SourceAPI}); err != nil {
		t.Fatal(err)
	}

	if reopened := send("loop", start.Add(50*time.Second), 1); !reopened[0].Regression || reopened[0].NotStored {
		t.Fatalf("regression over the cap: %+v", reopened)
	}

	if next := send("loop", start.Add(time.Minute), 4); next[2].NotStored || !next[3].NotStored {
		t.Fatalf("the next minute: %+v", next)
	}

	issue = storedIssue(database, "loop")

	if stored := storedEvents("loop"); stored != 7 || issue.EventCount != 15 || issue.NotStored != 8 {
		t.Fatalf("stored %d, count %d, not stored %d", stored, issue.EventCount, issue.NotStored)
	}
}

// A clock set back holds an issue's cap for a minute at most, not until it
// reaches the minute it had counted.
func TestEventsPerIssueCapAfterTheClockStepsBack(t *testing.T) {
	database := openTest(t)
	start := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)
	send := sendCapped(t, database, 3)
	send("loop", start, 3)

	if back := send("loop", start.Add(-time.Hour), 1); !back[0].NotStored {
		t.Fatalf("within the same minute the cap holds: %+v", back)
	}

	database.minute.since = time.Now().Add(-time.Minute)

	if later := send("loop", start.Add(-time.Hour+time.Minute), 4); later[2].NotStored || !later[3].NotStored {
		t.Fatalf("a minute later, by the process's clock: %+v", later)
	}

	if again := send("loop", start.Add(-time.Hour+time.Minute), 1); !again[0].NotStored {
		t.Fatalf("the events stored a minute later count again: %+v", again)
	}
}

// When a project's dropped data was last notified survives a reopen, and
// goes with its purge.
func TestDropNotices(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	database := openOnDisk(t, dir)
	at := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)

	for _, project := range []store.Project{{ID: 1, Name: "backend", PublicKey: "0123456789abcdef"}, {ID: 2, Name: "frontend", PublicKey: "abcdef0123456789"}} {
		if err := database.AddProjects(ctx, time.Now(), project); err != nil {
			t.Fatal(err)
		}

		if err := database.MarkDropNotice(project.ID, at); err != nil {
			t.Fatal(err)
		}
	}

	if err := database.DeleteProject(ctx, 2); err != nil {
		t.Fatal(err)
	}

	if err := purgeDeleted(ctx, database); err != nil {
		t.Fatal(err)
	}

	_ = database.Close()
	reopened := openOnDisk(t, dir)
	notices, err := reopened.DropNotices()

	if err != nil || len(notices) != 1 || !notices[1].Equal(at) {
		t.Fatalf("notices %v, %v: want only project 1 at %s", notices, err, at)
	}
}

// Dropped totals add up across saves and a reopen, start again after a quiet
// week, skip an unknown or deleted project and go with a purged one.
func TestDroppedTotals(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	database := openOnDisk(t, dir)
	start := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)

	for _, project := range []store.Project{{ID: 1, Name: "backend", PublicKey: "0123456789abcdef"}, {ID: 2, Name: "frontend", PublicKey: "abcdef0123456789"}} {
		if err := database.AddProjects(ctx, time.Now(), project); err != nil {
			t.Fatal(err)
		}
	}

	add := func(db *Store, projectID int, logs, events int64, at time.Time) {
		t.Helper()

		if err := db.AddDropped(ctx, []store.DroppedTotal{{ProjectID: projectID, Logs: logs, Events: events, Since: at, Last: at}}); err != nil {
			t.Fatal(err)
		}
	}

	add(database, 1, 100, 0, start)
	add(database, 2, 5, 5, start)
	add(database, 3, 1, 1, start)

	if err := database.DeleteProject(ctx, 2); err != nil {
		t.Fatal(err)
	}

	add(database, 2, 1, 1, start)

	if totals, err := database.DroppedTotals(ctx); err != nil || totals[2].Logs != 5 {
		t.Fatalf("totals of the deleted project %+v, %v: want 5 logs, as before its delete", totals[2], err)
	}

	if err := purgeDeleted(ctx, database); err != nil {
		t.Fatal(err)
	}

	_ = database.Close()
	reopened := openOnDisk(t, dir)
	later := start.Add(6 * 24 * time.Hour)
	add(reopened, 1, 20, 3, later)

	totals, err := reopened.DroppedTotals(ctx)
	want := store.DroppedTotal{ProjectID: 1, Logs: 120, Events: 3, Since: start, Last: later}

	if err != nil || len(totals) != 1 || totals[1] != want {
		t.Fatalf("totals %+v, %v: want only %+v", totals, err, want)
	}

	if read := totals[1].At(later.Add(store.DroppedQuiet)); !read.Last.IsZero() {
		t.Fatalf("a week after the last drop it reads %+v, want nothing", read)
	}

	restart := later.Add(store.DroppedQuiet + time.Hour)
	add(reopened, 1, 0, 7, restart)

	if totals, err := reopened.DroppedTotals(ctx); err != nil || totals[1] != (store.DroppedTotal{ProjectID: 1, Events: 7, Since: restart, Last: restart}) {
		t.Fatalf("after a quiet week %+v, %v: want 7 events since %s", totals[1], err, restart)
	}
}

// A batch that spans minutes caps each minute apart: what an issue stored
// in one minute does not count against the next.
func TestEventsPerIssueCapPerMinuteInABatch(t *testing.T) {
	database := openTest(t)
	start := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)

	var envelopes []Envelope

	for index, at := range []time.Time{start, start, start.Add(time.Minute), start.Add(time.Minute), start.Add(time.Minute)} {
		envelopes = append(envelopes, Envelope{EventsPerIssue: 2, Events: []store.NewEvent{{
			ProjectID: 1, EventID: fmt.Sprintf("%032x", index+1), Fingerprint: "loop", Title: "Error: loop",
			Level: "error", Timestamp: at, ReceivedAt: at, Payload: []byte(`{}`),
		}}})
	}

	if _, err := database.Write(envelopes); err != nil {
		t.Fatal(err)
	}

	if issue := storedIssue(database, "loop"); issue.Stored != 4 || issue.NotStored != 1 {
		t.Fatalf("stored %d, not stored %d: want 2 of each minute", issue.Stored, issue.NotStored)
	}
}

// failingEngine refuses every write while failing, as a full disk does.
type failingEngine struct {
	kv.Engine

	failing atomic.Bool
}

func (engine *failingEngine) Write(batch *kv.Batch, sync bool) error {
	if engine.failing.Load() {
		return errors.New("no space left on device")
	}

	return engine.Engine.Write(batch, sync)
}

// A store whose writes fail is not healthy though it still reads, until a write passes again.
func TestPingFailsWhileWritesFail(t *testing.T) {
	engine := &failingEngine{Engine: openMemoryEngine()}
	database, err := open(engine)

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = database.Close() })

	engine.failing.Store(true)

	if err := database.SaveLogs(context.Background(), []store.NewLog{{ProjectID: 1, Timestamp: time.Now(), Level: "info", Body: "disk"}}, 0); err == nil {
		t.Fatal("the write passed")
	}

	if err := database.Ping(context.Background()); err == nil {
		t.Error("the ping answers healthy while writes fail")
	}

	engine.failing.Store(false)

	if err := database.SaveLogs(context.Background(), []store.NewLog{{ProjectID: 1, Timestamp: time.Now(), Level: "info", Body: "disk"}}, 0); err != nil {
		t.Fatal(err)
	}

	if err := database.Ping(context.Background()); err != nil {
		t.Errorf("after a write passed: %v", err)
	}
}

func TestPagedSkipsTheOffsetAndStopsAtTheLimit(t *testing.T) {
	cases := []struct {
		offset, limit int
		want          []int
	}{
		{offset: 2, limit: 2, want: []int{20, 30}},
		{offset: -1, limit: 2, want: []int{0, 10}},
		{offset: 3, limit: 0, want: []int{30, 40}},
		{offset: 9, limit: 2, want: nil},
	}

	for _, test := range cases {
		var rows []int

		visit := paged(test.offset, test.limit, &rows, func(row int) int { return row * 10 })

		for row := range 5 {
			if !visit(row) {
				break
			}
		}

		if !slices.Equal(rows, test.want) {
			t.Errorf("offset %d limit %d: %v, want %v", test.offset, test.limit, rows, test.want)
		}
	}
}
