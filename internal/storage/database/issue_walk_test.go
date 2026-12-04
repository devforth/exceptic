package database

import (
	"bytes"
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/storage/kv"
	"github.com/devforth/exceptic/internal/storage/store"
)

// readCounter counts the point reads of keys under a prefix.
type readCounter struct {
	kv.Engine

	prefix []byte
	reads  atomic.Int64
}

func (engine *readCounter) Get(key []byte) ([]byte, error) {
	if engine.prefix != nil && bytes.HasPrefix(key, engine.prefix) {
		engine.reads.Add(1)
	}

	return engine.Engine.Get(key)
}

// The cleanup's walks over issues read each issue once: the walk's own
// read serves the batch, which does not read it again.
func TestIssueWalksReadEachIssueOnce(t *testing.T) {
	ctx := context.Background()
	engine := &readCounter{Engine: openMemoryEngine()}
	database, err := open(engine)

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		checkCollections(t, database)
		_ = database.Close()
	})

	clockAt(database, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))

	const issues = 30

	var ids []string

	for index := range issues {
		name := "resolved-" + string(rune('a'+index%26)) + string(rune('a'+index/26))
		writeEvents(t, database, name, "error", 3)
		ids = append(ids, storedIssue(database, name).ID)
	}

	if _, err := database.SetIssuesStatus(ctx, ids, store.StatusResolved, store.IgnoreBound{}, store.Actor{Source: store.SourceAPI}); err != nil {
		t.Fatal(err)
	}

	step := database.cleanupSteps(AllProjects)[2]

	if step.name != "events of resolved and ignored issues but the latest" {
		t.Fatalf("step 3 is %q", step.name)
	}

	// The issues' records, not their indexes (kv keys a record under its collection's name and "/").
	engine.prefix = []byte(database.issues.Name() + "/")

	err = database.update(func(writer *batchWriter) error {
		writer.counted = map[int]*CleanupCounts{}
		_, err := step.batch(writer, &cleanupCursor{batch: writer.batch, always: true})

		return err
	})

	if err != nil {
		t.Fatal(err)
	}

	if reads := engine.reads.Load(); reads > issues {
		t.Errorf("%d reads of issues to trim %d", reads, issues)
	}

	engine.prefix = nil

	for _, id := range ids {
		if stored := storedIssueByID(database, id).Stored; stored != 1 {
			t.Errorf("issue %s keeps %d events, want 1", id, stored)
		}
	}
}
