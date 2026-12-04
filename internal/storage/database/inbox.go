package database

import (
	"errors"
	"fmt"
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
	// ErrInboxHeld is an ErrInboxFull of memory while a compaction holds writes.
	ErrInboxHeld = fmt.Errorf("%w while a compaction holds writes", ErrInboxFull)
)

// ShareError is an ErrOverShare: the project holds Queued of the Counted
// bytes, over its part Own; while Held, of memory alone.
type ShareError struct {
	Queued, Own, Counted int64
	Held                 bool
}

func (err *ShareError) Error() string { return ErrOverShare.Error() }

func (err *ShareError) Unwrap() error { return ErrOverShare }

// InboxLimit: memory up to Total, then the inbox collection up to Disk (0: never); once
// both hold SharedFrom, a project going over Own is refused (both scaled to memory during a hold).
type InboxLimit struct {
	Total, Disk, Own, SharedFrom int64
}

// memoryInbox holds the envelopes accepted and not stored yet, in arrival order
// (TakeInbox); what does not fit, or a stop spills, goes to the inbox collection.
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

// AppendWithin keeps body in memory, or in the inbox collection once memory is full, until
// Write stores it; counted against limit under one lock, so concurrent requests never all pass.
func (database *Store) AppendWithin(projectID int, received time.Time, body []byte, limit InboxLimit) (InboxEntry, error) {
	if database.inboxClosed() {
		return InboxEntry{}, ErrInboxClosed
	}

	// Refused ones count too: a hold refuses a flood, which must still end it.
	database.ingested.add(database.now(), InboxSize(body), 0)

	size, disk, err := database.reserveInbox(projectID, MemorySize(body), InboxSize(body), limit)

	if err != nil {
		return InboxEntry{}, err
	}

	sequence, err := database.db.Next()

	if err != nil {
		database.addInbox(projectID, -size, disk)

		return InboxEntry{}, err
	}

	entry := InboxEntry{Sequence: sequence, ProjectID: projectID, Received: received.UTC(), Size: int(size)}

	if disk {
		err = database.writeInbox([]inboxRecord{{InboxEntry: entry, Body: body}})
	} else {
		err = database.keepInbox(entry, body)
	}

	if err != nil {
		database.addInbox(projectID, -size, disk)

		return InboxEntry{}, err
	}

	database.lastAppend.Store(time.Now().UnixNano())

	select {
	case database.memory.ready <- struct{}{}:
	default:
	}

	return entry, nil
}

// InboxSize is the bytes an entry of body counts in the inbox collection, as decodeInboxHead reads it.
func InboxSize(body []byte) int64 { return int64(inboxHeader + len(body)) }

// MemoryEntryOverhead is what an entry in memory holds besides its body: its map entry and queue slot (150 B measured).
const MemoryEntryOverhead = 160

// MemorySize is the bytes an entry of body counts in memory: the buffer keepInbox keeps and its overhead.
func MemorySize(body []byte) int64 {
	if copied(body) {
		return int64(len(body)) + MemoryEntryOverhead
	}

	return int64(cap(body)) + MemoryEntryOverhead
}

// copied says whether keepInbox keeps a copy of body: its buffer is much larger than it is.
func copied(body []byte) bool { return cap(body) > len(body)+len(body)/4 }

// keepInbox puts an entry in memory (a copy of body when copied).
func (database *Store) keepInbox(entry InboxEntry, body []byte) error {
	if copied(body) {
		body = append(make([]byte, 0, len(body)), body...)
	}

	database.memory.mutex.Lock()
	defer database.memory.mutex.Unlock()

	if database.memory.closed {
		return ErrInboxClosed
	}

	database.memory.entries[entry.Sequence] = inboxRecord{InboxEntry: entry, Body: body}
	database.memory.queue = append(database.memory.queue, entry.Sequence)

	return nil
}

// writeInbox writes entries to the inbox collection, without a sync (wroteUnsynced).
func (database *Store) writeInbox(records []inboxRecord) error {
	batch := kv.NewBatch(database.db.Engine)

	for _, record := range records {
		if err := database.inbox.Insert(batch, record); err != nil {
			return err
		}
	}

	if err := database.db.Write(batch, false); err != nil {
		return err
	}

	database.wroteUnsynced()

	return nil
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

// ReturnInbox puts entries TakeInbox took and nobody stored back at the front, in their order.
func (database *Store) ReturnInbox(entries []InboxEntry) {
	if len(entries) == 0 {
		return
	}

	database.memory.mutex.Lock()
	defer database.memory.mutex.Unlock()

	queue := make([]uint64, 0, len(entries)+len(database.memory.queue))

	for _, entry := range entries {
		queue = append(queue, entry.Sequence)
	}

	database.memory.queue = append(queue, database.memory.queue...)
}

// InboxReady receives after an append, when TakeInbox or Pending may find something.
func (database *Store) InboxReady() <-chan struct{} { return database.memory.ready }

// CloseInbox refuses every append from now on (ErrInboxClosed): the server is stopping.
func (database *Store) CloseInbox() {
	database.memory.mutex.Lock()
	defer database.memory.mutex.Unlock()

	database.memory.closed = true
}

func (database *Store) inboxClosed() bool {
	database.memory.mutex.Lock()
	defer database.memory.mutex.Unlock()

	return database.memory.closed
}

// SpillInbox writes the memory inbox's entries not taken yet to the inbox
// collection, so a stop loses none; it returns their bytes there (InboxSize).
func (database *Store) SpillInbox() (int64, error) {
	database.memory.mutex.Lock()

	records := make([]inboxRecord, 0, len(database.memory.queue))

	for _, sequence := range database.memory.queue {
		records = append(records, database.memory.entries[sequence])
	}

	database.memory.mutex.Unlock()

	if len(records) == 0 {
		return 0, nil
	}

	if err := database.writeInbox(records); err != nil {
		return 0, err
	}

	var spilled int64

	database.memory.mutex.Lock()

	for _, record := range records {
		delete(database.memory.entries, record.Sequence)
	}

	database.memory.queue = nil
	database.memory.mutex.Unlock()

	for _, record := range records {
		onDisk := InboxSize(record.Body)
		database.addInbox(record.ProjectID, -int64(record.Size), false)
		database.addInbox(record.ProjectID, onDisk, true)
		spilled += onDisk
	}

	return spilled, nil
}

// reserveInbox counts the project's next entry in memory, or on disk once memory is full (not
// during a hold, whose compaction new files would prolong: the parts are then of memory).
func (database *Store) reserveInbox(projectID int, memorySize, diskSize int64, limit InboxLimit) (size int64, disk bool, err error) {
	database.inboxMutex.Lock()

	defer database.inboxMutex.Unlock()

	memory, onDisk, held := database.inboxBytes.Load(), database.diskInbox.Load(), database.holding()
	queued, counted, room := database.inboxProjects[projectID], memory+onDisk, saturatedSum(limit.Total, limit.Disk)
	own, sharedFrom := limit.Own, limit.SharedFrom

	if held {
		whole := room
		queued, counted, room = database.inboxMemory[projectID], memory, limit.Total
		own, sharedFrom = partOf(own, room, whole), partOf(sharedFrom, room, whole)
	}

	toMemory := memory <= limit.Total
	size = diskSize

	if toMemory {
		size = memorySize
	}

	switch {
	case queued > 0 && own < room && counted >= sharedFrom && queued+size > own:
		return 0, false, &ShareError{Queued: queued, Own: own, Counted: counted, Held: held}
	case toMemory:
		database.inboxBytes.Add(size)
		database.inboxMemory[projectID] += size
	case onDisk < limit.Disk && !held:
		database.diskInbox.Add(size)

		disk = true
	case held:
		return 0, false, ErrInboxHeld
	default:
		return 0, false, ErrInboxFull
	}

	database.inboxProjects[projectID] += size

	return size, disk, nil
}

// partOf is value scaled from whole bytes to room.
func partOf(value, room, whole int64) int64 {
	if room <= 0 || room >= whole {
		return value
	}

	return int64(float64(value) * float64(room) / float64(whole))
}

// saturatedSum is a+b, or math.MaxInt64 past it.
func saturatedSum(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}

	return a + b
}

// holding says whether a compaction holds ingest's writes now.
func (database *Store) holding() bool {
	database.heldMutex.Lock()
	defer database.heldMutex.Unlock()

	return database.heldParts > 0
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

// SyncEvery is how often ingest's writes reach the disk (syncDue, wroteUnsynced).
const SyncEvery = time.Second

// syncDue says whether a write should wait for the disk: at most once every SyncEvery.
func (database *Store) syncDue() bool {
	now := time.Now().UnixNano()
	last := database.lastSync.Load()

	return now-last >= int64(SyncEvery) && database.lastSync.CompareAndSwap(last, now)
}

// wroteUnsynced arms one timer after a batch written without a sync: unless
// a synced write comes first, syncPending brings it to disk within about a second.
func (database *Store) wroteUnsynced() {
	database.unsyncedAt.Store(time.Now().UnixNano())

	database.syncMutex.Lock()
	defer database.syncMutex.Unlock()

	if database.syncTimer == nil && !database.closed.Load() {
		database.syncTimer = time.AfterFunc(SyncEvery, database.syncPending)
	}
}

// syncPending writes with a sync when a batch went without one since the last
// sync; one less than a second ago arms the timer again for the rest of the second.
func (database *Store) syncPending() {
	database.syncMutex.Lock()
	defer database.syncMutex.Unlock()

	database.syncTimer = nil
	last := database.lastSync.Load()

	switch {
	case database.closed.Load() || database.unsyncedAt.Load() < last:
		return
	case !database.syncDue():
		database.syncTimer = time.AfterFunc(time.Duration(last+int64(SyncEvery)-time.Now().UnixNano()), database.syncPending)

		return
	}

	_ = database.syncToDisk() // a failure leaves it to the next batch's sync
}

// stopSyncTimer stops the timer of wroteUnsynced, waiting for a sync it runs; Close syncs itself.
func (database *Store) stopSyncTimer() {
	database.syncMutex.Lock()
	defer database.syncMutex.Unlock()

	if database.syncTimer != nil {
		database.syncTimer.Stop()
		database.syncTimer = nil
	}
}

// stored forgets the memory entries Write stored.
func (database *Store) stored(sequences []uint64) {
	database.memory.mutex.Lock()
	defer database.memory.mutex.Unlock()

	for _, sequence := range sequences {
		delete(database.memory.entries, sequence)
	}
}

// InboxBytes returns the size of the waiting envelopes, in memory and on disk.
func (database *Store) InboxBytes() int64 {
	return database.inboxBytes.Load() + database.diskInbox.Load()
}

// MemoryInboxBytes and DiskInboxBytes return the parts of InboxBytes.
func (database *Store) MemoryInboxBytes() int64 { return database.inboxBytes.Load() }

func (database *Store) DiskInboxBytes() int64 { return database.diskInbox.Load() }

// InboxBytesOf returns the size of a project's waiting envelopes, in memory and on disk.
func (database *Store) InboxBytesOf(projectID int) int64 {
	database.inboxMutex.Lock()

	defer database.inboxMutex.Unlock()

	return database.inboxProjects[projectID]
}

// addInbox counts bytes of a project's entries entering (size > 0) or leaving memory or the disk.
func (database *Store) addInbox(projectID int, size int64, disk bool) {
	if disk {
		database.diskInbox.Add(size)
	} else {
		database.inboxBytes.Add(size)
	}

	database.inboxMutex.Lock()

	defer database.inboxMutex.Unlock()

	addTo(database.inboxProjects, projectID, size)

	if !disk {
		addTo(database.inboxMemory, projectID, size)
	}
}

// addTo adds size to a project's count, dropping it at zero.
func addTo(counts map[int]int64, projectID int, size int64) {
	if left := counts[projectID] + size; left != 0 {
		counts[projectID] = left
	} else {
		delete(counts, projectID)
	}
}

// Pending returns up to limit entries of the inbox collection after the
// sequence number, oldest first: what did not fit in memory, or a stop spilled.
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
		database.addInbox(entry.Record.ProjectID, int64(entry.Record.Size), true)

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
