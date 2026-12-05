package database

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/kv"
	"github.com/devforth/exceptic/internal/storage/store"
)

func clockAt(database *Store, at time.Time) { database.SetClock(func() time.Time { return at }) }

// cleanTo runs the steps down to goal bytes of the counters, without the size checks.
func (database *Store) cleanTo(ctx context.Context, goal int64) ([]CleanupStep, int, error) {
	run := CleanupRun{Status: cleanupRunning, Reached: 1, Goal: goal}
	err := database.advance(ctx, &run)

	return run.Steps, run.Reached, err
}

func writeLogs(t *testing.T, database *Store, level string, count int, body string) {
	t.Helper()

	logs := make([]store.NewLog, 0, count)

	for index := range count {
		logs = append(logs, store.NewLog{
			ProjectID: 1 + index%2, Timestamp: database.now(), Level: level, Body: fmt.Sprintf("%s %d", body, index),
			TraceID: fmt.Sprintf("trace-%d", index), SpanID: fmt.Sprintf("span-%d", index), Fingerprint: fmt.Sprintf("%s-%d", body, index),
		})
	}

	if err := database.SaveLogs(context.Background(), logs, 0); err != nil {
		t.Fatal(err)
	}
}

func writeEvents(t *testing.T, database *Store, fingerprint, level string, count int) {
	t.Helper()

	for index := range count {
		at := database.now().Add(time.Duration(index) * time.Second)

		_, err := database.SaveEvent(context.Background(), store.NewEvent{
			ProjectID: 1, EventID: fmt.Sprintf("%s-%d-%d", fingerprint, at.Unix(), index), Fingerprint: fingerprint, Title: fingerprint,
			Level: level, Timestamp: at, ReceivedAt: at, Payload: []byte(`{"exception":{}}`),
		})

		if err != nil {
			t.Fatal(err)
		}
	}
}

func countLogs(t *testing.T, database *Store, filter store.LogFilter) int {
	t.Helper()

	count, err := database.CountLogs(context.Background(), filter)

	if err != nil {
		t.Fatal(err)
	}

	return count.Count
}

func storedEvents(database *Store, fingerprint string) int {
	if issue := storedIssue(database, fingerprint); issue != nil {
		return issue.Stored
	}

	return -1
}

func bytesOf(database *Store, kind, rank byte) int64 {
	var total int64

	for counter, size := range database.db.Counters() {
		decoder := kv.Decode([]byte(counter), 0)

		if decoder.U8() == kind && (rank == 255 || decoder.U8() == rank) {
			total += size
		}
	}

	return total
}

// The month's steps on error logs (others go anyway): old logs and old events
// beyond the newest 20 of their issue go; recent data stays.
func TestCleanupOlderThanAMonth(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	clockAt(database, time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC))
	writeLogs(t, database, "error", 40, "old")
	writeEvents(t, database, "busy", "error", 30)

	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))
	writeLogs(t, database, "error", 10, "new")
	writeEvents(t, database, "busy", "error", 5)

	if _, _, err := database.cleanTo(ctx, database.logicalSize()); err != nil {
		t.Fatal(err)
	}

	if logs := countLogs(t, database, store.LogFilter{}); logs != 10 {
		t.Errorf("%d logs left, want the 10 new", logs)
	}

	if logs := countLogs(t, database, store.LogFilter{TraceID: "trace-3"}); logs != 1 {
		t.Errorf("trace of an old log: %d logs, want only the new one", logs)
	}

	// 30 old + 5 new: the old beyond the newest 20 go (15), the new stay.
	if stored := storedEvents(database, "busy"); stored != 20 {
		t.Errorf("busy keeps %d events, want 20", stored)
	}
}

// Deeper: debug logs always, error logs while needed, then events oldest
// first whatever their level (the latest of an issue stays), then the
// latest events, then the issues.
func TestCleanupGoesDeeper(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	clockAt(database, time.Date(2026, 10, 25, 9, 0, 0, 0, time.UTC))
	writeEvents(t, database, "old-error", "error", 5)
	clockAt(database, time.Date(2026, 11, 8, 9, 0, 0, 0, time.UTC))
	writeEvents(t, database, "new-warning", "warning", 5)
	writeLogs(t, database, "debug", 30, "debug")
	writeLogs(t, database, "error", 30, "error")
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))

	if _, _, err := database.cleanTo(ctx, database.logicalSize()-bytesOf(database, kindLog, levelRank("debug"))); err != nil {
		t.Fatal(err)
	}

	if debug, errors := countLogs(t, database, store.LogFilter{Levels: []string{"debug"}}), countLogs(t, database, store.LogFilter{Levels: []string{"error"}}); debug != 0 || errors != 30 {
		t.Fatalf("debug %d, error %d", debug, errors)
	}

	// A warning goes before any error (and before the error logs), newer or not, down to its latest.
	for range 10 {
		if storedEvents(database, "new-warning") == 1 {
			break
		}

		if _, _, err := database.cleanTo(ctx, database.logicalSize()-1); err != nil {
			t.Fatal(err)
		}
	}

	if countLogs(t, database, store.LogFilter{}) != 30 || storedEvents(database, "old-error") != 5 || storedEvents(database, "new-warning") != 1 {
		t.Fatalf("logs %d, old-error %d, new-warning %d", countLogs(t, database, store.LogFilter{}), storedEvents(database, "old-error"), storedEvents(database, "new-warning"))
	}

	// Every log and one event more: the oldest error goes.
	if _, _, err := database.cleanTo(ctx, bytesOf(database, kindEvent, 255)+bytesOf(database, kindIssue, 255)-1); err != nil {
		t.Fatal(err)
	}

	if countLogs(t, database, store.LogFilter{}) != 0 || storedEvents(database, "old-error") != 4 || storedEvents(database, "new-warning") != 1 {
		t.Fatalf("logs %d, old-error %d, new-warning %d", countLogs(t, database, store.LogFilter{}), storedEvents(database, "old-error"), storedEvents(database, "new-warning"))
	}

	// Nothing left to keep: the latest events go, then the issues.
	if _, _, err := database.cleanTo(ctx, 0); err != nil {
		t.Fatal(err)
	}

	if issues, _, _ := database.CountIssues(ctx, store.IssueFilter{}); issues != 0 || database.logicalSize() != 0 {
		t.Fatalf("issues %d, bytes %d", issues, database.logicalSize())
	}
}

// Error events older than a week go before recent ones, fatal or not.
func TestCleanupOlderThanAWeekFirst(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	clockAt(database, time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC))
	writeEvents(t, database, "week-old", "fatal", 5)
	clockAt(database, time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC))
	writeEvents(t, database, "recent", "error", 5)
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))

	// One event at a time: the week-old ones go first, down to their latest.
	for want := 4; want >= 1; want-- {
		if _, _, err := database.cleanTo(ctx, database.logicalSize()-1); err != nil {
			t.Fatal(err)
		}

		if old, recent := storedEvents(database, "week-old"), storedEvents(database, "recent"); old != want || recent != 5 {
			t.Fatalf("week-old keeps %d, recent %d; want %d and 5", old, recent, want)
		}
	}

	if _, _, err := database.cleanTo(ctx, database.logicalSize()-1); err != nil {
		t.Fatal(err)
	}

	if old, recent := storedEvents(database, "week-old"), storedEvents(database, "recent"); old != 1 || recent != 4 {
		t.Fatalf("then week-old keeps %d, recent %d; want 1 and 4", old, recent)
	}
}

// Resolved and ignored issues keep only their latest event whenever the
// cleanup runs; unresolved ones keep theirs.
func TestCleanupResolvedAndIgnored(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))

	for _, name := range []string{"resolved", "ignored", "open"} {
		writeEvents(t, database, name, "error", 4)
	}

	for name, status := range map[string]string{"resolved": store.StatusResolved, "ignored": store.StatusIgnored} {
		if _, err := database.SetIssuesStatus(ctx, []string{storedIssue(database, name).ID}, status, store.IgnoreBound{}, store.Actor{Source: store.SourceAPI}); err != nil {
			t.Fatal(err)
		}
	}

	if _, _, err := database.cleanTo(ctx, database.logicalSize()); err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]int{"resolved": 1, "ignored": 1, "open": 4} {
		if stored := storedEvents(database, name); stored != want {
			t.Errorf("%s keeps %d events, want %d", name, stored, want)
		}
	}
}

// At the limit the cleanup brings the database down; below it nothing
// happens.
func TestCleanupThreshold(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))
	writeLogs(t, database, "info", 200, "line")

	size, _ := database.db.Size()

	if report, _ := database.Cleanup(ctx, AllProjects, size*2); len(report.Steps) != 0 {
		t.Fatalf("cleaned below the limit: %v", report.Steps)
	}

	report, err := database.Cleanup(ctx, AllProjects, size)

	if err != nil || len(report.Steps) == 0 || report.SizeAfter > size*85/100 {
		t.Fatalf("at the limit: %+v %v", report, err)
	}
}

// Events older than a month keep the error and lose the rest; recent ones
// stay whole, and a second run finds nothing more to thin.
func TestCleanupThinsOldEvents(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	payload := `{"event_id":"x","level":"error","release":"1.2.3","message":"boom","stacktrace":{"frames":[{"function":"report","vars":{"key":"hidden"}}]},` +
		`"exception":{"values":[{"type":"Error","value":"boom","stacktrace":{"frames":[{"function":"handler","context_line":"throw","vars":{"token":"secret"}}]}}]},` +
		`"breadcrumbs":{"values":[{"message":"clicked"}]},"request":{"url":"https://example.com"},"tags":{"a":"b"},"contexts":{"os":{"name":"linux"}}}`

	save := func(fingerprint string, at time.Time) {
		_, err := database.SaveEvent(ctx, store.NewEvent{ProjectID: 1, EventID: fingerprint, Fingerprint: fingerprint, Title: "Error", Level: "error", Timestamp: at, ReceivedAt: at, Payload: []byte(payload)})

		if err != nil {
			t.Fatal(err)
		}
	}

	clockAt(database, time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC))
	save("old", database.now())
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))
	save("recent", database.now())

	before := database.logicalSize()

	if _, err := database.ReduceAging(ctx); err != nil {
		t.Fatal(err)
	}

	old, _ := database.GetEvent(ctx, 1, "old")
	recent, _ := database.GetEvent(ctx, 1, "recent")

	var kept map[string]json.RawMessage

	if err := json.Unmarshal(old.Payload, &kept); err != nil {
		t.Fatal(err)
	}

	if !old.Thinned || recent.Thinned || kept["breadcrumbs"] != nil || kept["request"] != nil || kept["exception"] == nil ||
		strings.Contains(string(old.Payload), "secret") || strings.Contains(string(old.Payload), "hidden") ||
		!strings.Contains(string(old.Payload), `"context_line":"throw"`) || !strings.Contains(string(old.Payload), `"function":"report"`) {
		t.Fatalf("old %v: %s; recent thinned %v", old.Thinned, old.Payload, recent.Thinned)
	}

	thinned := database.logicalSize()

	if thinned >= before {
		t.Fatalf("counters %d, before %d", thinned, before)
	}

	if reduced, err := database.ReduceAging(ctx); err != nil || len(reduced) != 0 || database.logicalSize() != thinned {
		t.Fatalf("thinned again: %d, %+v, %v", database.logicalSize(), reduced, err)
	}
}

// Logs go first; then every issue down to its newest 20 events; only then
// events older than a month down to one per issue.
func TestCleanupOrderOfEvents(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	clockAt(database, time.Date(2026, 9, 1, 9, 0, 0, 0, time.UTC))
	writeEvents(t, database, "both", "error", 10)
	writeEvents(t, database, "old", "error", 10)
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))
	writeEvents(t, database, "both", "error", 3)
	writeEvents(t, database, "recent", "error", 25)
	writeLogs(t, database, "error", 10, "error")

	// A little at a time: no old event goes while logs are left or an issue has more than 20.
	for range 100 {
		if storedEvents(database, "old") == 1 {
			break
		}

		if _, _, err := database.cleanTo(ctx, database.logicalSize()-1); err != nil {
			t.Fatal(err)
		}

		if storedEvents(database, "both") < 13 || storedEvents(database, "old") < 10 {
			if logs, recent := countLogs(t, database, store.LogFilter{}), storedEvents(database, "recent"); logs != 0 || recent != 20 {
				t.Fatalf("old events went while %d logs were left and recent had %d events", logs, recent)
			}
		}
	}

	for fingerprint, want := range map[string]int{"both": 3, "old": 1, "recent": 20} {
		if stored := storedEvents(database, fingerprint); stored != want {
			t.Errorf("then %s keeps %d events, want %d", fingerprint, stored, want)
		}
	}
}

// Events below error (debug, info, warning) go before any error event or
// error log, oldest first, down to the latest of their issue.
func TestCleanupMinorEventsBeforeErrors(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	clockAt(database, time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC))
	writeEvents(t, database, "error", "error", 5)
	clockAt(database, time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC))
	writeEvents(t, database, "info", "info", 5)
	writeEvents(t, database, "warning", "warning", 5)
	writeLogs(t, database, "error", 5, "error")
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))

	// A little at a time: nothing of the errors goes while a minor event can.
	for range 20 {
		if storedEvents(database, "info") == 1 && storedEvents(database, "warning") == 1 {
			break
		}

		if _, _, err := database.cleanTo(ctx, database.logicalSize()-1); err != nil {
			t.Fatal(err)
		}

		if errors, logs := storedEvents(database, "error"), countLogs(t, database, store.LogFilter{}); errors != 5 || logs != 5 {
			t.Fatalf("errors went first: %d error events, %d error logs left", errors, logs)
		}
	}

	if info, warning := storedEvents(database, "info"), storedEvents(database, "warning"); info != 1 || warning != 1 {
		t.Fatalf("info keeps %d, warning %d; want the latest of each", info, warning)
	}

	// Then the error logs go before the error events.
	if _, _, err := database.cleanTo(ctx, database.logicalSize()-1); err != nil {
		t.Fatal(err)
	}

	if errors, logs := storedEvents(database, "error"), countLogs(t, database, store.LogFilter{}); errors != 5 || logs != 4 {
		t.Fatalf("next: %d error events, %d error logs; want 5 and 4", errors, logs)
	}
}

// Logs below error go oldest first and only while needed, like error logs
// after them: only the first steps (old and orphaned data) run in full.
func TestCleanupMinorLogsOldestFirstToTheGoal(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	clockAt(database, time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC))
	writeLogs(t, database, "info", 20, "old")
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))
	writeLogs(t, database, "warn", 20, "new")
	writeLogs(t, database, "error", 20, "error")

	// A goal one byte under the size: the oldest minor log goes, nothing more.
	if _, _, err := database.cleanTo(ctx, database.logicalSize()-1); err != nil {
		t.Fatal(err)
	}

	old := countLogs(t, database, store.LogFilter{Levels: []string{"info"}})
	newer := countLogs(t, database, store.LogFilter{Levels: []string{"warn"}})
	errors := countLogs(t, database, store.LogFilter{Levels: []string{"error"}})

	if old != 19 || newer != 20 || errors != 20 {
		t.Fatalf("info %d, warn %d, error %d; want 19, 20 and 20: only the oldest minor log deleted", old, newer, errors)
	}
}

// On disk, the cleanup compacts what it deleted, so the next check sees
// the smaller size and deletes nothing more.
func TestCleanupDoesNotRepeat(t *testing.T) {
	ctx := context.Background()
	database, err := Open(t.TempDir())

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = database.Close() })

	// Random text, which does not compress: the files make the size.
	random := rand.New(rand.NewPCG(1, 2))

	for day := range 6 {
		clockAt(database, time.Date(2026, 11, 1+day, 9, 0, 0, 0, time.UTC))

		for range 10 {
			logs := make([]store.NewLog, 0, 500)

			for range 500 {
				logs = append(logs, store.NewLog{ProjectID: 1, Timestamp: database.now(), Level: "info", Body: fmt.Sprintf("%x %x %x %x", random.Uint64(), random.Uint64(), random.Uint64(), random.Uint64())})
			}

			if err := database.SaveLogs(ctx, logs, 0); err != nil {
				t.Fatal(err)
			}
		}
	}

	// Compacted first, then half of that: the cleanup has to delete.
	if err := database.db.CompactRange(nil, nil); err != nil {
		t.Fatal(err)
	}

	size, _ := database.db.Size()
	limit := size / 2
	first, err := database.Cleanup(ctx, AllProjects, limit)

	// Smaller on disk; below the limit is not certain on a database this
	// small, where goleveldb's own files weigh.
	if err != nil || len(first.Steps) == 0 || first.SizeAfter >= first.SizeBefore {
		t.Fatalf("first run: %+v, %v (limit %d)", first, err, limit)
	}

	if runs, err := database.CleanupHistory(ctx, 10); err != nil || len(runs) != 1 || runs[0].Reached < store.CleanupAlwaysSteps || runs[0].SizeBefore == 0 {
		t.Fatalf("history: %+v, %v", runs, err)
	}

	left := database.logicalSize()

	if second, err := database.Cleanup(ctx, AllProjects, limit); err != nil || len(second.Steps) != 0 || database.logicalSize() != left {
		t.Fatalf("second run deleted again: %+v, %v", second, err)
	}

	checkCollections(t, database)
}

// The package's tests compact at once, and any envelope within quietFor is ingest;
// TestCompactInboxWhenQuiet sets its own wait, TestQuietUnderATrickle the server's rate.
func init() { quietFor, quietBytes = 0, 0 }

// The inbox holds envelopes as the SDKs sent them, credentials included; once
// processed, their bytes leave the files at a compaction, which waits until
// ingest is quiet (under writes goleveldb would repeat it for as long as they last).
func TestCompactInboxWhenQuiet(t *testing.T) {
	quietFor = 300 * time.Millisecond

	t.Cleanup(func() { quietFor = 0 })

	dir := t.TempDir()
	database, err := Open(dir)

	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = database.Close() }()

	raw := []byte(`{"request":{"headers":{"Cookie":"sid=7f3a9c2e5b8d1046e9a2c7b4f0d3851a"}}}`)
	entry, err := database.appendOnDisk(1, time.Now(), raw)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := database.Write([]Envelope{{Sequence: entry.Sequence, InboxSize: entry.Size, InboxProject: entry.ProjectID}}); err != nil {
		t.Fatal(err)
	}

	if err := database.CompactInbox(context.Background()); err != nil || !filesHold(t, dir, raw) {
		t.Fatalf("compacted while ingest was busy: %v", err)
	}

	time.Sleep(quietFor)

	if err := database.CompactInbox(context.Background()); err != nil {
		t.Fatal(err)
	}

	// goleveldb removes replaced files in the background.
	for deadline := time.Now().Add(10 * time.Second); filesHold(t, dir, raw); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("a processed envelope is still in the database files")
		}
	}
}

// The compaction at start runs at once: no envelope has come yet.
func TestQuietAtStart(t *testing.T) {
	quietFor = time.Minute

	t.Cleanup(func() { quietFor = 0 })

	database := openTest(t)

	if !database.quiet() {
		t.Error("busy right after opening")
	}

	if _, err := database.Append(1, time.Now(), []byte(`{}`)); err != nil {
		t.Fatal(err)
	}

	if database.quiet() {
		t.Error("quiet right after an envelope came")
	}
}

// A trickle under defaultQuietBytes is quiet, so the compactions that wait for
// quiet ingest still run; a faster stream is not, and is quiet again once it stops.
func TestQuietUnderATrickle(t *testing.T) {
	quietFor, quietBytes = time.Hour, defaultQuietBytes

	t.Cleanup(func() { quietFor, quietBytes = 0, 0 })

	database := openTest(t)
	at := time.Unix(1_800_000_000, 0)

	database.SetClock(func() time.Time { return at })

	// An event with its logs, as an application sends them.
	body := make([]byte, 20<<10)
	stream := func(perSecond, seconds int) {
		for range seconds {
			at = at.Add(time.Second)

			for range perSecond {
				entry, err := database.Append(1, at, body)

				if err != nil {
					t.Fatal(err)
				}

				if _, err := database.Write([]Envelope{{Sequence: entry.Sequence, InboxSize: entry.Size, InboxProject: 1}}); err != nil {
					t.Fatal(err)
				}
			}
		}
	}

	stream(1, 2*quietSeconds)

	if !database.quiet() {
		t.Errorf("an envelope of %d KB a second is not quiet", len(body)>>10)
	}

	stream(int(defaultQuietBytes/quietSeconds/int64(len(body)))+2, 2*quietSeconds)

	if database.quiet() {
		t.Error("a stream over the quiet rate is quiet")
	}

	// Held, the writer stores nothing: what comes counts alone, refused or not.
	at = at.Add(quietSeconds * time.Second)
	held := database.HoldIngest()

	t.Cleanup(held)

	for range 2 * quietSeconds {
		at = at.Add(time.Second)

		for range int(defaultQuietBytes*3/2/quietSeconds/int64(len(body))) + 1 {
			if _, err := database.AppendWithin(1, at, body, InboxLimit{Total: int64(len(body)), Own: math.MaxInt64}); err != nil && !errors.Is(err, ErrInboxHeld) {
				t.Fatal(err)
			}
		}
	}

	if database.quiet() {
		t.Error("a stream over the quiet rate, held, is quiet")
	}

	at = at.Add(quietSeconds * time.Second)

	if !database.quiet() {
		t.Error("not quiet once the stream stopped")
	}
}

// filesHold says whether a file of the database holds data.
func filesHold(t *testing.T, dir string, data []byte) bool {
	t.Helper()

	entries, err := os.ReadDir(filepath.Join(dir, engineName))

	if err != nil {
		t.Fatal(err)
	}

	for _, entry := range entries {
		// A file may go between the listing and the read.
		content, err := os.ReadFile(filepath.Join(dir, engineName, entry.Name()))

		if err == nil && bytes.Contains(content, data) {
			return true
		}
	}

	return false
}

// The latest events go only for issues not seen for a week; a more recent
// issue keeps its event until the issues themselves go.
func TestCleanupLatestEventsOfWeekOldIssues(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	clockAt(database, time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC))
	writeEvents(t, database, "quiet", "error", 1)
	clockAt(database, time.Date(2026, 11, 8, 9, 0, 0, 0, time.UTC))
	writeEvents(t, database, "recent", "error", 1)
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))

	// As much as the quiet issue's event takes: that event goes, the recent
	// issue's stays, and both issues stay.
	quietEvent := database.db.Counter(sizeCounter(kindEvent, levelRank("error"), dayOf(time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC))))

	if _, _, err := database.cleanTo(ctx, database.logicalSize()-quietEvent); err != nil {
		t.Fatal(err)
	}

	if quiet, recent := storedEvents(database, "quiet"), storedEvents(database, "recent"); quiet != 0 || recent != 1 {
		t.Fatalf("quiet keeps %d, recent %d; want 0 and 1", quiet, recent)
	}
}

// Each step that deleted something is recorded with its number and what it
// deleted per project; Reached is the last step that ran.
func TestCleanupCountsPerStep(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	clockAt(database, time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC))
	writeLogs(t, database, "error", 40, "old")

	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))

	before := database.logicalSize()

	writeLogs(t, database, "info", 10, "minor")

	// Down to half the minor logs: the old ones go in full (step 1), the minor ones oldest first
	// until the goal (step 4).
	steps, reached, err := database.cleanTo(ctx, (database.logicalSize()-before)/2)

	if err != nil {
		t.Fatal(err)
	}

	if reached != 4 || len(steps) != 2 {
		t.Fatalf("reached %d, steps %+v", reached, steps)
	}

	old, minor := steps[0], steps[1]

	if old.Number != 1 || old.Projects[1].Logs != 20 || old.Projects[2].Logs != 20 || old.Freed <= 0 {
		t.Fatalf("step 1: %+v %+v %+v", old, old.Projects[1], old.Projects[2])
	}

	if gone := minor.Projects[1].Logs + minor.Projects[2].Logs; minor.Number != 4 || gone < 4 || gone > 6 {
		t.Fatalf("step 4: %+v", minor)
	}
}

// Every step that ran has its time, in parts: waiting for the write lock
// (held here by another write, as ingest holds it), deleting with it held and
// writing; a step that deleted nothing too (step 2 here), so the
// steps add up to what the run worked.
func TestCleanupStepTime(t *testing.T) {
	database := openTest(t)
	clockAt(database, time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC))
	writeLogs(t, database, "error", 40, "old")
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))

	const held = 100 * time.Millisecond

	locked, done := make(chan struct{}), make(chan error)

	go func() {
		done <- database.db.Update(false, func(*kv.Batch) error {
			close(locked)
			time.Sleep(held)

			return nil
		})
	}()

	<-locked

	run := CleanupRun{Status: cleanupRunning, Reached: 1, Goal: database.logicalSize()}
	started := time.Now()
	err := database.advance(context.Background(), &run)
	worked := time.Since(started)

	if err := errors.Join(err, <-done); err != nil {
		t.Fatal(err)
	}

	if len(run.Steps) != 1 || run.Steps[0].Number != 1 {
		t.Fatalf("steps that deleted %+v", run.Steps)
	}

	numbers := []int{}

	for _, step := range run.Times {
		numbers = append(numbers, step.Number)
	}

	if !slices.Equal(numbers, []int{1, 2, 3}) {
		t.Fatalf("steps timed %v, want every step that ran", numbers)
	}

	if first := run.Times[0]; first.Waited < held {
		t.Errorf("step 1 waited %s, want the lock held %s", first.Waited, held)
	}

	if second := run.Times[1]; second.Deleting <= 0 || second.Wrote <= 0 {
		t.Errorf("step 2: %+v", second)
	}

	// What the steps took is what the run worked, but for the pauses between batches.
	if took := run.StepsTook(); took > worked || worked-took > 50*time.Millisecond {
		t.Errorf("steps %s of %s worked", took, worked)
	}
}

// The history keeps the newest store.CleanupRunsKept runs, newest first.
func TestCleanupHistory(t *testing.T) {
	database := openTest(t)

	for index := range store.CleanupRunsKept + 5 {
		if err := database.saveCleanup(&CleanupRun{Limit: int64(index)}); err != nil {
			t.Fatal(err)
		}
	}

	runs, err := database.CleanupHistory(context.Background(), store.CleanupRunsKept+10)

	if err != nil {
		t.Fatal(err)
	}

	if len(runs) != store.CleanupRunsKept || runs[0].Limit != store.CleanupRunsKept+4 || runs[len(runs)-1].Limit != 5 {
		t.Fatalf("%d runs, newest %d, oldest %d", len(runs), runs[0].Limit, runs[len(runs)-1].Limit)
	}
}

// runBatch runs one batch of a step from position, as if records were already done in it.
func runBatch(t *testing.T, database *Store, number int, position []byte, records int) ([]byte, bool) {
	t.Helper()

	var finished bool

	cursor := &cleanupCursor{position: position, always: true, records: records}

	err := database.update(func(writer *batchWriter) error {
		var err error

		cursor.batch = writer.batch
		finished, err = database.cleanupSteps(AllProjects)[number-1].batch(writer, cursor)

		return err
	})

	if err != nil {
		t.Fatal(err)
	}

	return cursor.position, finished
}

// A batch judges every issue as it is then: one seen again after the step
// started keeps its events.
func TestCleanupJudgesIssuesAsTheyAre(t *testing.T) {
	database := openTest(t)
	clockAt(database, time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC))
	writeEvents(t, database, "first", "error", 1)
	clockAt(database, time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC))
	writeEvents(t, database, "second", "error", 1)
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))

	// Step 10: the first batch has room for one issue.
	position, finished := runBatch(t, database, 10, nil, cleanupChunk-1)

	if finished || storedEvents(database, "first") != 0 || storedEvents(database, "second") != 1 {
		t.Fatalf("first batch: finished %v, first %d, second %d", finished, storedEvents(database, "first"), storedEvents(database, "second"))
	}

	writeEvents(t, database, "second", "error", 1)

	if _, finished := runBatch(t, database, 10, position, 0); !finished || storedEvents(database, "second") != 2 {
		t.Fatalf("seen again, second keeps %d events (finished %v)", storedEvents(database, "second"), finished)
	}

	// Step 3: an issue reopened between batches keeps its events.
	writeEvents(t, database, "reopened", "error", 3)

	issue := storedIssue(database, "reopened")

	if _, err := database.SetIssuesStatus(context.Background(), []string{storedIssue(database, "first").ID, issue.ID}, store.StatusResolved, store.IgnoreBound{}, store.Actor{}); err != nil {
		t.Fatal(err)
	}

	position, _ = runBatch(t, database, 3, nil, cleanupChunk)

	if _, err := database.SetIssuesStatus(context.Background(), []string{issue.ID}, store.StatusUnresolved, store.IgnoreBound{}, store.Actor{}); err != nil {
		t.Fatal(err)
	}

	if _, finished := runBatch(t, database, 3, position, 0); !finished || storedEvents(database, "reopened") != 3 {
		t.Fatalf("reopened keeps %d events (finished %v)", storedEvents(database, "reopened"), finished)
	}
}

// Step 11 goes on inside an issue whose events take more than a batch after
// the last event it deleted, so no batch walks the deleted keys again.
func TestCleanupGoesOnInsideAnIssue(t *testing.T) {
	database := openTest(t)
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))
	writeEvents(t, database, "large", "error", 30)
	issueID := storedIssue(database, "large").ID

	position, finished := runBatch(t, database, 11, nil, cleanupChunk-10)

	if finished || storedEvents(database, "large") != 20 {
		t.Fatalf("first batch: finished %v, %d events left", finished, storedEvents(database, "large"))
	}

	decoder := kv.Decode(position, 0)
	decoder.U64()
	decoder.Text()
	started, from := decoder.Text(), decoder.U64()
	next, err := database.events.Primary(kv.Text(issueID)).Head().First(database.db)

	if err != nil || started != issueID || from == 0 || next.Record.Sequence < from {
		t.Fatalf("position: issue %q, from %d; next event %d (%v)", started, from, next.Record.Sequence, err)
	}

	if _, finished := runBatch(t, database, 11, position, 0); !finished || storedIssue(database, "large") != nil {
		t.Fatalf("second batch: finished %v, issue left %v", finished, storedIssue(database, "large") != nil)
	}
}

// A step that is not always stops once it freed what is needed, even inside one issue.
func TestCleanupStopsAtTheGoal(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))
	writeEvents(t, database, "busy", "error", 300)

	steps, reached, err := database.cleanTo(ctx, database.logicalSize()-1)

	if err != nil {
		t.Fatal(err)
	}

	// Step 6 deletes one event.
	if reached != 6 || storedEvents(database, "busy") != 299 || len(steps) != 1 || steps[0].Projects[1].Events != 1 {
		t.Fatalf("reached %d, busy keeps %d, steps %+v", reached, storedEvents(database, "busy"), steps)
	}
}

// A batch ends by time too, so it never holds the write lock long: cut at
// once, every batch still goes forward and the run deletes the same.
func TestCleanupBatchesEndByTime(t *testing.T) {
	batchTime := cleanupBatchTime
	cleanupBatchTime = time.Nanosecond

	t.Cleanup(func() { cleanupBatchTime = batchTime })

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)

	defer cancel()

	database := openTest(t)
	clockAt(database, time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC))
	writeLogs(t, database, "error", 40, "old")
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))

	run := CleanupRun{Status: cleanupRunning, Reached: 1, Goal: database.logicalSize()}
	batches := 0

	for run.Reached <= len(database.cleanupSteps(AllProjects)) && ctx.Err() == nil {
		reached := run.Reached

		if err := database.advance(ctx, &run); err != nil {
			t.Fatal(err)
		}

		batches++

		if run.Reached == reached {
			break
		}
	}

	if ctx.Err() != nil {
		t.Fatal("the run never ended: a batch cut by time went nowhere")
	}

	if len(run.Steps) != 1 || run.Steps[0].Number != 1 || run.Steps[0].Projects[1].Logs+run.Steps[0].Projects[2].Logs != 40 {
		t.Fatalf("steps %+v", run.Steps)
	}
}

// A run frees what it set out to at its start: data arriving meanwhile is new,
// no part of it, and is not deleted to make room for itself.
func TestCleanupFreesWhatItStartedWith(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))
	writeLogs(t, database, "info", 100, "minor")

	counted := database.logicalSize()
	run := CleanupRun{Status: cleanupRunning, Reached: 1, Counted: counted, Goal: counted / 2}

	// Arrived after the start: as much again.
	writeLogs(t, database, "info", 100, "later")

	if err := database.advance(ctx, &run); err != nil {
		t.Fatal(err)
	}

	var freed int64

	for _, step := range run.Steps {
		freed += step.Freed
	}

	if freed < counted/2 || freed > counted/2+counted/20 {
		t.Fatalf("freed %d of %d counted at the start, want about half", freed, counted)
	}

	if run.ToFree(database.logicalSize()) > 0 {
		t.Fatalf("still %d to free", run.ToFree(database.logicalSize()))
	}
}

// A run stopped by a restart goes on from its step and position.
func TestCleanupGoesOn(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	clockAt(database, time.Date(2026, 9, 1, 9, 0, 0, 0, time.UTC))
	writeLogs(t, database, "info", 10, "old")
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))
	writeLogs(t, database, "error", 10, "error")

	// Stopped at step 7 with the goal still ahead; steps 1 to 6 do not run again.
	run := CleanupRun{Status: cleanupRunning, Reached: 7, Goal: database.logicalSize() - bytesOf(database, kindLog, levelRank("error")), Limit: 1 << 40, Order: cleanupOrder()}

	if err := database.saveCleanup(&run); err != nil {
		t.Fatal(err)
	}

	runs, err := database.cleanupPass(ctx, 1<<40)

	if err != nil || len(runs) != 1 {
		t.Fatalf("runs: %+v, %v", runs, err)
	}

	done := runs[0]

	if err != nil || done.Status != cleanupDone || done.Reached != 7 || len(done.Steps) != 1 || done.Steps[0].Number != 7 {
		t.Fatalf("run: %+v, %v", done, err)
	}

	if old, errors := countLogs(t, database, store.LogFilter{Levels: []string{"info"}}), countLogs(t, database, store.LogFilter{Levels: []string{"error"}}); old != 10 || errors != 0 {
		t.Fatalf("old info logs %d, error logs %d; want 10 and 0", old, errors)
	}

	if runs, _ := database.CleanupHistory(ctx, 10); len(runs) != 1 || runs[0].Status != cleanupDone {
		t.Fatalf("history: %+v", runs)
	}
}

// A run left running by a version with other steps ends there: its step
// and position would be another step's. The next pass starts a new run.
func TestCleanupStopsWhenStepsChanged(t *testing.T) {
	for name, order := range map[string]string{"other steps": "0", "saved before the order": ""} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			database := openTest(t)
			clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))
			writeLogs(t, database, "error", 10, "error")

			run := CleanupRun{Status: cleanupRunning, Reached: 7, Position: []byte{1}, Goal: database.logicalSize() - bytesOf(database, kindLog, levelRank("error")), Limit: 1 << 40, Order: order}

			if err := database.saveCleanup(&run); err != nil {
				t.Fatal(err)
			}

			if _, err := database.cleanupPass(ctx, 1<<40); err != nil {
				t.Fatal(err)
			}

			if errors := countLogs(t, database, store.LogFilter{}); errors != 10 {
				t.Errorf("%d error logs left, want 10", errors)
			}

			if runs, _ := database.CleanupHistory(ctx, 10); len(runs) != 1 || runs[0].Status != cleanupFailed || runs[0].Error != "stopped: the cleanup's steps changed" {
				t.Fatalf("history: %+v", runs)
			}
		})
	}
}

// A run stopped by a restart that changed MAX_DATABASE_SIZE, or turned it
// off, ends there: its goal came from the old limit.
func TestCleanupStopsWhenLimitChanged(t *testing.T) {
	for name, test := range map[string]struct {
		maxBytes int64
		reason   string
	}{
		"raised":     {1 << 40, "stopped: MAX_DATABASE_SIZE changed to 1.0 TB"},
		"turned off": {0, "stopped: MAX_DATABASE_SIZE turned off"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			database := openTest(t)
			clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))
			writeLogs(t, database, "error", 10, "error")

			run := CleanupRun{Status: cleanupRunning, Reached: 7, Goal: database.logicalSize() - bytesOf(database, kindLog, levelRank("error")), Limit: 1, Order: cleanupOrder()}

			if err := database.saveCleanup(&run); err != nil {
				t.Fatal(err)
			}

			if _, err := database.cleanupPass(ctx, test.maxBytes); err != nil {
				t.Fatal(err)
			}

			if errors := countLogs(t, database, store.LogFilter{}); errors != 10 {
				t.Errorf("%d error logs left, want 10", errors)
			}

			if runs, _ := database.CleanupHistory(ctx, 10); len(runs) != 1 || runs[0].Status != cleanupFailed || runs[0].Error != test.reason {
				t.Fatalf("history: %+v", runs)
			}
		})
	}
}

// Error and fatal logs go together, oldest first.
func TestCleanupErrorAndFatalOldestFirst(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	clockAt(database, time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC))
	writeLogs(t, database, "fatal", 1, "old")
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))
	writeLogs(t, database, "error", 1, "new")

	if _, _, err := database.cleanTo(ctx, database.logicalSize()-1); err != nil {
		t.Fatal(err)
	}

	if fatal, errors := countLogs(t, database, store.LogFilter{Levels: []string{"fatal"}}), countLogs(t, database, store.LogFilter{Levels: []string{"error"}}); fatal != 0 || errors != 1 {
		t.Fatalf("fatal %d, error %d; want the older fatal gone", fatal, errors)
	}
}

// An issue fed by a loop loses its events beyond the newest of each issue
// (step 6) before any error or fatal log goes (step 7).
func TestCleanupTrimsIssuesBeforeErrorLogs(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))
	writeLogs(t, database, "error", 10, "error")
	writeEvents(t, database, "loop", "error", 300)

	steps, reached, err := database.cleanTo(ctx, database.logicalSize()-bytesOf(database, kindEvent, 255)/2)

	if err != nil {
		t.Fatal(err)
	}

	if errors := countLogs(t, database, store.LogFilter{}); errors != 10 || reached != 6 || len(steps) != 1 || steps[0].Number != 6 {
		t.Fatalf("error logs %d, reached %d, steps %+v", errors, reached, steps)
	}

	if stored := storedEvents(database, "loop"); stored < 20 || stored >= 300 {
		t.Fatalf("loop keeps %d events", stored)
	}
}

// Logs of the ten minutes around the cutoff are not older than a month for sure; they stay.
func TestCleanupMonthBoundary(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	clockAt(database, time.Date(2026, 10, 1, 8, 45, 0, 0, time.UTC))
	writeLogs(t, database, "error", 1, "older")
	clockAt(database, time.Date(2026, 10, 1, 9, 8, 0, 0, time.UTC))
	writeLogs(t, database, "error", 1, "younger")
	clockAt(database, time.Date(2026, 10, 31, 9, 2, 0, 0, time.UTC))

	if _, _, err := database.cleanTo(ctx, database.logicalSize()); err != nil {
		t.Fatal(err)
	}

	if older, younger := countLogs(t, database, store.LogFilter{Query: "older"}), countLogs(t, database, store.LogFilter{Query: "younger"}); older != 0 || younger != 1 {
		t.Fatalf("older %d, younger %d; want 0 and 1", older, younger)
	}
}

// Thinning never makes an event bigger, and keeps <, > and & as they are.
func TestThinNeverGrows(t *testing.T) {
	plain := []byte(`{"exception":{"values":[{"type":"Error","stacktrace":{"frames":[{"function":"<anonymous>","module":"a&b"}]}}]}}`)

	if thinned := thinPayload(plain); string(thinned) != string(plain) {
		t.Fatalf("nothing to thin, got %s", thinned)
	}

	withExtra := []byte(`{"exception":{"values":[{"type":"Error","stacktrace":{"frames":[{"function":"<anonymous>","vars":{"a":1}}]}}]},"breadcrumbs":{"values":[1,2,3]}}`)
	thinned := thinPayload(withExtra)

	if len(thinned) >= len(withExtra) || !strings.Contains(string(thinned), "<anonymous>") || strings.Contains(string(thinned), "vars") {
		t.Fatalf("thinned: %s", thinned)
	}
}

// The store's step counts, shown by the UI, match the steps.
func TestCleanupStepCounts(t *testing.T) {
	steps := openTest(t).cleanupSteps(AllProjects)
	always := 0

	for _, step := range steps {
		if step.always {
			always++
		}
	}

	if len(steps) != store.CleanupSteps || always != store.CleanupAlwaysSteps || !steps[always-1].always {
		t.Fatalf("%d steps, %d always; the store says %d and %d", len(steps), always, store.CleanupSteps, store.CleanupAlwaysSteps)
	}
}

// The steps deleting events oldest first but the latest of each issue pass
// over the events of issues with one stored event by their keys: a flood of
// distinct errors (each its own issue) is not read event by event to delete
// the few that can go.
func TestOldestEventsPassOverSingleEventIssues(t *testing.T) {
	database := openTest(t)
	clockAt(database, scenarioNow)

	const singles, several, each = 20_000, 20, 5

	at := scenarioNow.Add(-48 * time.Hour)
	event := func(fingerprint string, index int) store.NewEvent {
		received := at.Add(time.Duration(index) * time.Millisecond)

		return store.NewEvent{ProjectID: 1, EventID: fmt.Sprintf("%s-%d", fingerprint, index), Fingerprint: fingerprint, Title: fingerprint,
			Level: "info", Timestamp: received, ReceivedAt: received, Payload: []byte(`{}`)}
	}

	for start := 0; start < singles; start += 5000 {
		events := make([]store.NewEvent, 0, 5000)

		for index := start; index < start+5000; index++ {
			events = append(events, event(fmt.Sprintf("single-%d", index), index))

			if index%(singles/several) == 0 {
				for copy := range each {
					events = append(events, event(fmt.Sprintf("several-%d", index), singles+index*each+copy))
				}
			}
		}

		if _, err := database.Write([]Envelope{{Events: events}}); err != nil {
			t.Fatal(err)
		}
	}

	step := database.cleanupSteps(AllProjects)[4]

	if step.name != "events below error but the latest of their issue" {
		t.Fatalf("step 5 is %q", step.name)
	}

	var position []byte

	read, deleted, batches := 0, 0, 0
	started := time.Now()

	for finished := false; !finished; batches++ {
		err := database.update(func(writer *batchWriter) error {
			writer.counted = map[int]*CleanupCounts{}
			cursor := &cleanupCursor{batch: writer.batch, position: position, always: true}

			var err error

			finished, err = step.batch(writer, cursor)
			position, read = cursor.position, read+cursor.records
			deleted += writer.count(1).Events

			return err
		})

		if err != nil {
			t.Fatal(err)
		}
	}

	t.Logf("%d batches, %d events read, %d deleted in %s", batches, read, deleted, time.Since(started))

	if deleted != several*(each-1) {
		t.Errorf("deleted %d events, want %d", deleted, several*(each-1))
	}

	if read > several*each {
		t.Errorf("read %d events to delete %d: the single-event issues were read", read, deleted)
	}

	for _, issue := range database.issueIDs(func(issue *issueRecord) bool { return issue.Stored != 1 }) {
		t.Errorf("issue %s keeps %d events", issue, storedIssueByID(database, issue).Stored)
	}
}

func storedIssueByID(database *Store, id string) *issueRecord {
	issue, err := database.issues.Get(database.db, kv.K(kv.Text(id)))

	if err != nil {
		return nil
	}

	return &issue
}

// Step 6 passes over no issue whose events grow between its batches: it
// walks the issues storing more than it keeps from the top at every batch,
// so an issue that stored more after a batch, past the one the batch stopped
// at, is trimmed too (a position in an index of counts would leave it).
func TestTrimCopiesFollowsGrowingIssues(t *testing.T) {
	database := openTest(t)
	clockAt(database, time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC))
	writeEvents(t, database, "loop", "error", 60)
	writeEvents(t, database, "other", "error", 40)

	// The first batch has room for 10 events: it stops halfway through "loop".
	if _, finished := runBatch(t, database, 6, nil, cleanupChunk-10); finished {
		t.Fatal("the first batch finished")
	}

	clockAt(database, time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC))
	writeEvents(t, database, "other", "error", 40)

	for range 10 {
		if _, finished := runBatch(t, database, 6, nil, 0); finished {
			break
		}
	}

	issues, err := database.ListIssues(context.Background(), store.IssueFilter{})

	if err != nil || len(issues) != 2 {
		t.Fatal(issues, err)
	}

	for _, issue := range issues {
		if issue.Stored != config.OldEventsPerIssue {
			t.Errorf("%s stores %d events, want %d", issue.Title, issue.Stored, config.OldEventsPerIssue)
		}
	}

	checkCollections(t, database)
}

// A run due goes before a backlog of old events to thin: the slowed run
// takes the whole pass, and thinning waits for the next one.
func TestDueCleanupGoesBeforeThinning(t *testing.T) {
	database := openTest(t)
	clockAt(database, time.Date(2026, 9, 1, 9, 0, 0, 0, time.UTC))
	writeEvents(t, database, "old", "error", cleanupChunk+1)
	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))

	rest := cleanupRest
	cleanupRest = time.Second

	t.Cleanup(func() { cleanupRest = rest })

	live, _ := measuredUsage(t, database)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)

	defer cancel()

	// The run stops at the time limit and goes on at the next pass.
	if err := database.CheckSize(ctx, live*9/10, slog.New(slog.DiscardHandler)); err != nil && strings.HasPrefix(err.Error(), "thinning") {
		t.Fatal(err)
	}

	if runs, err := database.CleanupHistory(context.Background(), 10); err != nil || len(runs) != 1 {
		t.Fatalf("runs %+v, %v: the cleanup did not start", runs, err)
	}

	if thinned := thinnedEvents(t, database); thinned > 0 {
		t.Errorf("thinning went up to event %d before the run due", thinned)
	}

	// With no run due, the same pass thins them.
	cleanupRest = rest

	if err := database.CheckSize(context.Background(), live*10, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}

	if thinned := thinnedEvents(t, database); thinned == 0 {
		t.Error("no event thinned in a pass with no run due")
	}
}

// thinnedEvents is how many error events thinning went past (thinBefore's progress).
func thinnedEvents(t *testing.T, database *Store) uint64 {
	t.Helper()

	progress, err := database.thin.Get(database.db, kv.K(kv.U8(levelRank("error"))))

	if errors.Is(err, kv.ErrNotFound) {
		return 0
	}

	if err != nil {
		t.Fatal(err)
	}

	return progress.Sequence
}

// The events below error keep the newest stored event of each issue, also
// when the events after it were over the cap and only counted.
func TestMinorEventsKeepTheNewestStored(t *testing.T) {
	database := openTest(t)
	start := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)
	event := func(index int, level string) Envelope {
		at := start.Add(time.Duration(index) * time.Second)

		return Envelope{EventsPerIssue: 2, Events: []store.NewEvent{{
			ProjectID: 1, EventID: fmt.Sprintf("%032x", index), Fingerprint: "mixed", Title: "Error: mixed",
			Level: level, Timestamp: at, ReceivedAt: at, Payload: []byte(`{}`),
		}}}
	}

	if _, err := database.Write([]Envelope{event(0, "error"), event(1, "warning"), event(2, "warning"), event(3, "warning")}); err != nil {
		t.Fatal(err)
	}

	err := database.update(func(writer *batchWriter) error {
		writer.counted = map[int]*CleanupCounts{}
		_, err := database.scope(AllProjects).deleteOldestEvents(time.Time{}, minorRanks)(writer, &cleanupCursor{batch: writer.batch, always: true})

		return err
	})

	if err != nil {
		t.Fatal(err)
	}

	if _, err := database.GetEvent(context.Background(), 1, fmt.Sprintf("%032x", 1)); err != nil {
		t.Errorf("the newest stored event of the issue: %v", err)
	}
}

// Over the start, the size check purges deleted projects whole, the oldest deletion
// first, before any run: enough freed, no run starts and the live project keeps all.
func TestCheckSizePurgesDeletedProjectsFirst(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	seedShares(t, database, 100, 100, 100)
	clockAt(database, scenarioNow)

	for project := 1; project <= 3; project++ {
		writeProjectLogs(t, database, project, 2000)
	}

	for _, project := range []int{3, 2} {
		if err := database.DeleteProject(ctx, project); err != nil {
			t.Fatal(err)
		}

		clockAt(database, scenarioNow.Add(time.Hour))
	}

	size, _, err := database.liveSize()

	if err != nil {
		t.Fatal(err)
	}

	// Over the start with all three, under it once one is gone.
	maxBytes := int64(float64(size) / 0.95)

	if runs := checkSizeOnly(t, database, maxBytes); len(runs) != 0 {
		t.Fatalf("runs after purging a deleted project: %+v", runs)
	}

	for project, want := range map[int]int{1: 2000, 2: 2000, 3: 0} {
		if logs := projectLogs(t, database, project); logs != want {
			t.Errorf("project %d keeps %d logs, want %d", project, logs, want)
		}
	}

	if _, err := database.GetProject(ctx, 3); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the purged project's record: %v", err)
	}
}

// A purge the size check started and its time limit stopped is finished by
// the purge job, which it wakes; during a backup the size check purges nothing.
func TestPurgeFirstStoppedOrDuringABackup(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	seedShares(t, database, 100, 100)
	writeProjectLogs(t, database, 1, 100)
	writeProjectLogs(t, database, 2, deleteChunk+100)

	if err := database.DeleteProject(ctx, 2); err != nil {
		t.Fatal(err)
	}

	size, _, err := database.liveSize()

	if err != nil {
		t.Fatal(err)
	}

	database.backups.Add(1)

	if err := database.purgeDeletedFirst(ctx, size); err != nil {
		t.Fatal(err)
	}

	database.backups.Add(-1)

	if logs := projectLogs(t, database, 2); logs != deleteChunk+100 {
		t.Fatalf("a purge during a backup deleted %d logs", deleteChunk+100-logs)
	}

	if err := database.purgeDeletedFirst(stopAfterABatch{ctx, database}, size); err != nil {
		t.Fatal(err)
	}

	if logs := projectLogs(t, database, 2); logs != 100 {
		t.Fatalf("the stopped purge left %d logs, want 100", logs)
	}

	select {
	case <-database.purgeWake:
	default:
		t.Fatal("a stopped purge did not wake the purge job")
	}

	if err := database.PurgeProjects(ctx); err != nil {
		t.Fatal(err)
	}

	if logs := projectLogs(t, database, 2); logs != 0 {
		t.Fatalf("the purge job left %d logs of the purge started", logs)
	}
}

// stopAfterABatch ends once a batch deleted logs of the purge's test.
type stopAfterABatch struct {
	context.Context
	database *Store
}

func (ctx stopAfterABatch) Err() error {
	if logs, _, _ := ctx.database.logs.Primary().Count(ctx.database.db, 0); logs < deleteChunk+200 {
		return context.DeadlineExceeded
	}

	return nil
}
