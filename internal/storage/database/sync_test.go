package database

import (
	"sync"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/storage/kv"
	"github.com/devforth/exceptic/internal/storage/store"
)

// syncEngine records when each write came and whether it waited for the disk.
type syncEngine struct {
	kv.Engine

	mutex  sync.Mutex
	writes []syncWrite
}

type syncWrite struct {
	at   time.Time
	sync bool
}

func (engine *syncEngine) Write(batch *kv.Batch, sync bool) error {
	engine.mutex.Lock()
	engine.writes = append(engine.writes, syncWrite{time.Now(), sync})
	engine.mutex.Unlock()

	return engine.Engine.Write(batch, sync)
}

func (engine *syncEngine) since(at time.Time) (synced, unsynced int) {
	engine.mutex.Lock()
	defer engine.mutex.Unlock()

	for _, write := range engine.writes {
		switch {
		case write.at.Before(at):
		case write.sync:
			synced++
		default:
			unsynced++
		}
	}

	return synced, unsynced
}

// After a burst of batches written without a sync, one synced write follows
// within about a second though nothing else comes, then none while idle.
func TestBurstIsSyncedWithinASecond(t *testing.T) {
	engine, err := openEngine(Location(t.TempDir()))

	if err != nil {
		t.Fatal(err)
	}

	recording := &syncEngine{Engine: engine}
	database, err := open(recording)

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = database.Close() })
	seedShares(t, database, 100)

	burst := time.Now()

	for range 20 {
		logs := []store.NewLog{{ProjectID: 1, Timestamp: time.Now(), Level: "info", Body: "request handled"}}

		if _, err := database.Write([]Envelope{{Logs: logs}}); err != nil {
			t.Fatal(err)
		}

		time.Sleep(5 * time.Millisecond)
	}

	ended := time.Now()
	_, burstUnsynced := recording.since(burst)

	time.Sleep(2500 * time.Millisecond)

	if synced, unsynced := recording.since(ended); burstUnsynced == 0 || synced != 1 || unsynced != 0 {
		t.Errorf("%d batches of the burst unsynced; in 2.5 s idle after it %d synced and %d unsynced writes, want 1 and 0", burstUnsynced, synced, unsynced)
	}
}
