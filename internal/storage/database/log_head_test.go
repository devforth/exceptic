package database

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/kv"
	"github.com/devforth/exceptic/internal/storage/store"
)

// oldLogMeta is logMeta in the order logs were stored before Body moved last.
type oldLogMeta struct {
	Sequence       uint64    `json:"seq"`
	ReceivedDay    int32     `json:"day"`
	ProjectID      int       `json:"project_id"`
	Timestamp      time.Time `json:"timestamp"`
	Level          string    `json:"level"`
	SeverityNumber int       `json:"severity_number,omitempty"`
	Body           string    `json:"body"`
	TraceID        string    `json:"trace_id,omitempty"`
	SpanID         string    `json:"span_id,omitempty"`
	Fingerprint    string    `json:"fingerprint,omitempty"`
}

func encodeOldLog(t testing.TB, record logRecord) []byte {
	t.Helper()

	meta := record.logMeta
	value, err := withTail(oldLogMeta{
		Sequence: meta.Sequence, ReceivedDay: meta.ReceivedDay, ProjectID: meta.ProjectID, Timestamp: meta.Timestamp,
		Level: meta.Level, SeverityNumber: meta.SeverityNumber, Body: meta.Body, TraceID: meta.TraceID,
		SpanID: meta.SpanID, Fingerprint: meta.Fingerprint,
	}, record.Attributes)

	if err != nil {
		t.Fatal(err)
	}

	return value
}

// The head of a log is every field but the body and attributes, in either
// order of the fields, and it cannot be written back.
func TestLogHeadDecodesBothOrders(t *testing.T) {
	full := logRecord{
		logMeta: logMeta{
			Sequence: 42, ReceivedDay: 20400, ProjectID: 7, Timestamp: time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC),
			Level: "warning", SeverityNumber: 13, Body: `a "quoted" body with "body": inside`,
			TraceID: "trace", SpanID: "span", Fingerprint: "fingerprint",
		},
		Attributes: []byte(`{"key":{"type":"string","value":"value"}}`),
	}
	bare := full
	bare.TraceID, bare.SpanID, bare.Fingerprint = "", "", ""

	for _, record := range []logRecord{full, bare} {
		newer, err := encodeLog(record)

		if err != nil {
			t.Fatal(err)
		}

		want := record.logMeta
		want.Body = ""

		for name, value := range map[string][]byte{"new": newer, "old": encodeOldLog(t, record)} {
			head, err := decodeLogHead(value)

			if err != nil {
				t.Fatalf("%s order: %v", name, err)
			}

			if head.logMeta != want || head.Attributes != nil || !head.head {
				t.Errorf("%s order: head %+v, want %+v without attributes", name, head, want)
			}

			if _, err := encodeLog(head); !errors.Is(err, errLogHead) {
				t.Errorf("%s order: a head was encoded (%v)", name, err)
			}
		}
	}
}

// The cleanup and the project purge delete logs by their head, stored in
// either order, and every counter stays exact (openTest verifies).
func TestCleanupDeletesLogsByTheirHead(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	clockAt(database, time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC))
	writeLogs(t, database, "error", 20, "old")
	writeLogs(t, database, "info", 20, "old")

	// Half of them as stored before Body moved last: the same bytes reordered.
	lower, _ := database.logs.KeyRange()
	index := 0

	err := database.db.Update(true, func(batch *kv.Batch) error {
		return database.logs.Primary().Each(database.db, func(entry kv.Entry[logRecord]) (bool, error) {
			if index++; index%2 == 0 {
				batch.Put(append(append([]byte{}, lower...), entry.Key...), encodeOldLog(t, entry.Record))
			}

			return true, nil
		})
	})

	if err != nil {
		t.Fatal(err)
	}

	for _, project := range []int{AllProjects, 1} {
		scope := cleanupScope{database: database, project: project}

		err := scope.logs(levelRank("error")).Each(database.db, func(entry kv.Entry[logRecord]) (bool, error) {
			if !entry.Record.head || entry.Record.Body != "" {
				t.Fatalf("project %d: the cleanup's walk decoded a log's body", project)
			}

			return true, nil
		})

		if err != nil {
			t.Fatal(err)
		}
	}

	// Project 2's logs by the purge, then the rest, a month old, by the cleanup.
	if err := database.AddProjects(ctx, database.now(), store.Project{ID: 2, Name: "frontend", PublicKey: "abcdef0123456789"}); err != nil {
		t.Fatal(err)
	}

	if err := database.DeleteProject(ctx, 2); err != nil {
		t.Fatal(err)
	}

	if _, err := database.purgeProject(ctx, 2, true); err != nil {
		t.Fatal(err)
	}

	if logs := countLogs(t, database, store.LogFilter{ProjectIDs: []int{2}}); logs != 0 {
		t.Fatalf("%d logs of the purged project left", logs)
	}

	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))

	if _, _, err := database.cleanTo(ctx, database.logicalSize()); err != nil {
		t.Fatal(err)
	}

	if logs := countLogs(t, database, store.LogFilter{}); logs != 0 {
		t.Errorf("%d logs left, want none", logs)
	}

	if bytes := bytesOf(database, kindLog, 255); bytes != 0 {
		t.Errorf("the log counters hold %d bytes, want none", bytes)
	}
}

// BenchmarkLogDecode compares the whole decode of a log of the largest body
// with its head, stored with Body last and in the older order.
func BenchmarkLogDecode(b *testing.B) {
	record := logRecord{
		logMeta: logMeta{
			Sequence: 42, ReceivedDay: 20400, ProjectID: 7, Timestamp: time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC),
			Level: "info", Body: strings.Repeat(`line "quoted" `, config.MaxLogBodyBytes/14), TraceID: "trace", Fingerprint: "fingerprint",
		},
		Attributes: []byte(`{"key":{"type":"string","value":"value"}}`),
	}
	newer, err := encodeLog(record)

	if err != nil {
		b.Fatal(err)
	}

	older := encodeOldLog(b, record)

	for _, decoder := range []struct {
		name   string
		value  []byte
		decode func([]byte) (logRecord, error)
	}{{"full", newer, decodeLog}, {"head", newer, decodeLogHead}, {"head-old-order", older, decodeLogHead}} {
		b.Run(decoder.name, func(b *testing.B) {
			for b.Loop() {
				if _, err := decoder.decode(decoder.value); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
