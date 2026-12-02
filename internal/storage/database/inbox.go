package database

import (
	"bytes"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/devforth/exceptic/internal/storage/kv"
)

// ErrInboxFull and ErrOverShare: AppendWithin refused the envelope by its
// InboxLimit; ErrInboxClosed: the server is stopping (CloseInbox).
var (
	ErrInboxFull   = errors.New("the inbox is full")
	ErrOverShare   = errors.New("the project holds its share of the inbox")
	ErrInboxClosed = errors.New("the inbox is closed: the server is stopping")
)

// InboxLimit bounds what AppendWithin accepts: the inbox already holding
// more than Total, or a project holding something going over Own, refuses it.
// Own holds only once the inbox holds SharedFrom.
type InboxLimit struct {
	Total, Own, SharedFrom int64
}

// memoryInbox holds the envelopes accepted and not stored yet, in arrival
// order (queue, taken by TakeInbox). Entries of the inbox collection come
// only from servers before it, read once at start (Pending).
type memoryInbox struct {
	mutex   sync.Mutex
	entries map[uint64]inboxRecord
	queue   []uint64
	ready   chan struct{}
	closed  bool
}

// Append keeps an entry without a bound (AppendWithin).
func (database *Store) Append(projectID int, received time.Time, body []byte) (InboxEntry, error) {
	return database.AppendWithin(projectID, received, body, InboxLimit{Total: math.MaxInt64, Own: math.MaxInt64})
}

// AppendWithin keeps a copy of body in memory until Write stores it. Its bytes
// are counted against limit under one lock, so concurrent requests never all pass on one count.
// A body whose buffer is much larger than it is copied, so the queue holds no unused capacity.
func (database *Store) AppendWithin(projectID int, received time.Time, body []byte, limit InboxLimit) (InboxEntry, error) {
	size := int64(inboxHeader + len(body))

	if cap(body) > len(body)+len(body)/4 {
		body = bytes.Clone(body)
	}

	if err := database.reserveInbox(projectID, size, limit); err != nil {
		return InboxEntry{}, err
	}

	sequence, err := database.db.Next()

	if err != nil {
		database.addInbox(projectID, -size)

		return InboxEntry{}, err
	}

	entry := InboxEntry{Sequence: sequence, ProjectID: projectID, Received: received.UTC(), Size: int(size)}

	database.memory.mutex.Lock()

	if database.memory.closed {
		database.memory.mutex.Unlock()
		database.addInbox(projectID, -size)

		return InboxEntry{}, ErrInboxClosed
	}

	database.memory.entries[sequence] = inboxRecord{InboxEntry: entry, Body: body}
	database.memory.queue = append(database.memory.queue, sequence)
	database.memory.mutex.Unlock()
	database.lastAppend.Store(time.Now().UnixNano())

	select {
	case database.memory.ready <- struct{}{}:
	default:
	}

	return entry, nil
}

// TakeInbox takes up to most entries of the memory inbox, oldest first, for
// storing; they stay readable (InboxBody) until Write stores them.
func (database *Store) TakeInbox(most int) []InboxEntry {
	database.memory.mutex.Lock()
	defer database.memory.mutex.Unlock()

	count := min(most, len(database.memory.queue))
	entries := make([]InboxEntry, 0, count)

	for _, sequence := range database.memory.queue[:count] {
		entries = append(entries, database.memory.entries[sequence].InboxEntry)
	}

	database.memory.queue = database.memory.queue[count:]

	if len(database.memory.queue) == 0 {
		database.memory.queue = nil
	}

	return entries
}

// InboxReady receives after an append, when TakeInbox may find something.
func (database *Store) InboxReady() <-chan struct{} { return database.memory.ready }

// CloseInbox refuses every append from now on (ErrInboxClosed), so nothing
// is accepted after the queue was stored at shutdown.
func (database *Store) CloseInbox() {
	database.memory.mutex.Lock()
	defer database.memory.mutex.Unlock()

	database.memory.closed = true
}

// reserveInbox counts size bytes of the project's next entry unless limit refuses them.
func (database *Store) reserveInbox(projectID int, size int64, limit InboxLimit) error {
	database.inboxMutex.Lock()

	defer database.inboxMutex.Unlock()

	queued := database.inboxProjects[projectID]

	switch {
	case database.inboxBytes.Load() > limit.Total:
		return ErrInboxFull
	case queued > 0 && database.inboxBytes.Load() >= limit.SharedFrom && queued+size > limit.Own:
		return ErrOverShare
	}

	database.inboxBytes.Add(size)
	database.inboxProjects[projectID] = queued + size

	return nil
}

// InboxBody returns the body of an entry; found is false once it is stored.
func (database *Store) InboxBody(sequence uint64) (body []byte, found bool, err error) {
	database.memory.mutex.Lock()
	record, inMemory := database.memory.entries[sequence]
	database.memory.mutex.Unlock()

	if inMemory {
		return record.Body, true, nil
	}

	if database.diskInbox.Load() == 0 {
		return nil, false, nil
	}

	value, err := database.inbox.GetValue(database.db, sequenceKey(sequence))

	switch {
	case errors.Is(err, kv.ErrNotFound):
		return nil, false, nil
	case err != nil:
		return nil, false, err
	}

	body, err = inboxBody(value)

	return body, err == nil, err
}

// onDisk says of each envelope whether its entry is in the inbox collection, not in memory.
func (database *Store) onDisk(envelopes []Envelope) []bool {
	onDisk := make([]bool, len(envelopes))

	if database.diskInbox.Load() == 0 {
		return onDisk
	}

	database.memory.mutex.Lock()
	defer database.memory.mutex.Unlock()

	for index, envelope := range envelopes {
		_, inMemory := database.memory.entries[envelope.Sequence]
		onDisk[index] = envelope.Sequence != 0 && !inMemory
	}

	return onDisk
}

// syncDue says whether a write should wait for the disk: at most once a second.
func (database *Store) syncDue() bool {
	now := time.Now().UnixNano()
	last := database.lastSync.Load()

	return now-last >= int64(time.Second) && database.lastSync.CompareAndSwap(last, now)
}

// stored forgets the memory entries Write stored.
func (database *Store) stored(sequences []uint64) {
	database.memory.mutex.Lock()
	defer database.memory.mutex.Unlock()

	for _, sequence := range sequences {
		delete(database.memory.entries, sequence)
	}
}

// InboxBytes returns the size of the waiting envelopes: in memory and on disk (from an older server).
func (database *Store) InboxBytes() int64 {
	return database.inboxBytes.Load() + database.diskInbox.Load()
}

// MemoryInboxBytes returns the size of the envelopes waiting in memory.
func (database *Store) MemoryInboxBytes() int64 {
	return database.inboxBytes.Load()
}

// InboxBytesOf returns the size of a project's envelopes waiting in memory.
func (database *Store) InboxBytesOf(projectID int) int64 {
	database.inboxMutex.Lock()

	defer database.inboxMutex.Unlock()

	return database.inboxProjects[projectID]
}

// addInbox counts bytes of a project's entries entering (size > 0) or leaving the inbox.
func (database *Store) addInbox(projectID int, size int64) {
	database.inboxBytes.Add(size)
	database.inboxMutex.Lock()

	defer database.inboxMutex.Unlock()

	if left := database.inboxProjects[projectID] + size; left != 0 {
		database.inboxProjects[projectID] = left
	} else {
		delete(database.inboxProjects, projectID)
	}
}

// Pending returns up to limit entries of the inbox collection after the
// sequence number, oldest first: what an older server left on disk.
func (database *Store) Pending(after uint64, limit int) ([]InboxEntry, error) {
	var entries []InboxEntry

	if database.diskInbox.Load() == 0 {
		return nil, nil
	}

	query := database.inbox.Primary().From(kv.U64(after + 1)).Head()

	err := query.Each(database.db, func(entry kv.Entry[inboxRecord]) (bool, error) {
		entries = append(entries, entry.Record.InboxEntry)

		return len(entries) < limit, nil
	})

	return entries, err
}

func (database *Store) loadInboxSize() error {
	return database.inbox.Primary().Head().Each(database.db, func(entry kv.Entry[inboxRecord]) (bool, error) {
		database.diskInbox.Add(int64(entry.Record.Size))

		return true, nil
	})
}

// holdIngest holds ingest's writes for a compaction until release.
func (database *Store) holdIngest() (release func()) {
	database.heldMutex.Lock()

	if database.heldParts == 0 {
		database.heldEnd = make(chan struct{})
	}

	database.heldParts++
	database.heldMutex.Unlock()

	database.ingestWrites.Lock()

	return func() {
		database.ingestWrites.Unlock()
		database.heldMutex.Lock()

		defer database.heldMutex.Unlock()

		if database.heldParts--; database.heldParts == 0 {
			close(database.heldEnd)
			database.heldEnd = nil
		}
	}
}

// HoldIngest holds ingest's writes as a compaction does, until release (tests).
func (database *Store) HoldIngest() (release func()) { return database.holdIngest() }

// waitForWrites takes ingestWrites for reading, waiting out a compaction
// unless EndHolds was called; release is a no-op when it went past one.
func (database *Store) waitForWrites() (release func()) {
	for !database.ingestWrites.TryRLock() {
		select {
		case <-database.holdEnd():
		case <-database.ending:
			return func() {}
		}
	}

	return database.ingestWrites.RUnlock
}

// holdEnd closes when the compaction holding ingest now ends; closed already when none does.
func (database *Store) holdEnd() <-chan struct{} {
	database.heldMutex.Lock()
	defer database.heldMutex.Unlock()

	if database.heldEnd == nil {
		return closedChannel
	}

	return database.heldEnd
}

var closedChannel = func() chan struct{} {
	channel := make(chan struct{})
	close(channel)

	return channel
}()

// EndHolds lets ingest's writes past a compaction from now on: the queue in
// memory is stored at shutdown instead of waiting for a compaction that cannot be cut short.
func (database *Store) EndHolds() {
	database.endOnce.Do(func() { close(database.ending) })
}
