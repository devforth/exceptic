package database

import (
	"runtime"
	"testing"
	"time"
)

// An entry in memory counts the buffer it holds, not only its body.
func TestMemoryEntryCountsItsBuffer(t *testing.T) {
	database := openTest(t)
	body := make([]byte, 1000, 1240) // under 1.25 times its length: kept without a copy

	entry, err := database.Append(1, time.Now(), body)

	if err != nil {
		t.Fatal(err)
	}

	if entry.Size < cap(body) {
		t.Fatalf("entry counts %d bytes, its body holds %d", entry.Size, cap(body))
	}
}

// The memory queue counts about what its entries hold on the heap, overhead included.
func TestMemoryQueueCountsWhatItHolds(t *testing.T) {
	database := openTest(t)
	received := time.Now()

	var before, after runtime.MemStats

	runtime.GC()
	runtime.ReadMemStats(&before)

	for range 20000 {
		if _, err := database.Append(1, received, make([]byte, 200)); err != nil {
			t.Fatal(err)
		}
	}

	runtime.GC()
	runtime.ReadMemStats(&after)

	counted := database.MemoryInboxBytes()
	held := int64(after.HeapAlloc) - int64(before.HeapAlloc)

	if held > counted+counted/10 {
		t.Fatalf("20000 entries of 200 bytes: the memory queue counts %d bytes and holds %d (%.2fx)", counted, held, float64(held)/float64(counted))
	}
}
