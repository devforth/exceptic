package database

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/devforth/exceptic/internal/storage/kv"
)

// ErrCompacting: the envelope could not wait out a compaction part; ingest answers 429.
var ErrCompacting = errors.New("the database is compacting its files")

// ErrInboxFull and ErrOverShare: AppendWithin refused the envelope by its InboxLimit.
var (
	ErrInboxFull = errors.New("the inbox is full")
	ErrOverShare = errors.New("the project holds its share of the inbox")
)

// InboxLimit bounds what AppendWithin accepts: the inbox already holding
// more than Total, or a project holding something going over Own, refuses it.
// Own holds only once the inbox holds SharedFrom; Holds: what the request
// holds while it waits for a part (0: the body).
type InboxLimit struct {
	Total, Own, SharedFrom, Holds int64
}

// Append writes an entry without a bound (AppendWithin).
func (database *Store) Append(projectID int, received time.Time, body []byte) (InboxEntry, error) {
	return database.AppendWithin(context.Background(), projectID, received, body, InboxLimit{Total: math.MaxInt64, Own: math.MaxInt64})
}

// AppendWithin writes without a sync: the writer's next synced batch takes it to disk.
// While a compaction part runs it waits for its end (waitForPart). Its bytes
// are counted before the write, checked against limit under one lock, so
// concurrent requests never all pass on one count.
func (database *Store) AppendWithin(ctx context.Context, projectID int, received time.Time, body []byte, limit InboxLimit) (entry InboxEntry, err error) {
	holds := limit.Holds

	if holds == 0 {
		holds = int64(len(body))
	}

	if err := database.waitForPart(ctx, projectID, holds); err != nil {
		return InboxEntry{}, err
	}

	defer database.ingestWrites.RUnlock()

	size := int64(inboxHeader + len(body))

	if err := database.reserveInbox(projectID, size, limit); err != nil {
		return InboxEntry{}, err
	}

	defer func() {
		if err != nil {
			database.addInbox(projectID, -size)
		}
	}()

	sequence, err := database.db.Next()

	if err != nil {
		return InboxEntry{}, err
	}

	entry = InboxEntry{Sequence: sequence, ProjectID: projectID, Received: received.UTC(), Size: int(size)}
	batch := kv.NewBatch(database.db.Engine)

	if err := database.inbox.Insert(batch, inboxRecord{InboxEntry: entry, Body: body}); err != nil {
		return InboxEntry{}, err
	}

	if err := database.db.Write(batch, false); err != nil {
		return InboxEntry{}, err
	}

	database.lastAppend.Store(time.Now().UnixNano())

	return entry, nil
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

// InboxBytes returns the size of the waiting envelopes.
func (database *Store) InboxBytes() int64 {
	return database.inboxBytes.Load()
}

// InboxBytesOf returns the size of a project's waiting envelopes.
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

// Pending returns up to limit entries after the sequence number, oldest first, except skipped ones; bodies are not read.
func (database *Store) Pending(after uint64, limit int, skip func(sequence uint64) bool) ([]InboxEntry, error) {
	var entries []InboxEntry

	query := database.inbox.Primary().From(kv.U64(after + 1)).Head()

	err := query.Each(database.db, func(entry kv.Entry[inboxRecord]) (bool, error) {
		if skip == nil || !skip(entry.Record.Sequence) {
			entries = append(entries, entry.Record.InboxEntry)
		}

		return len(entries) < limit, nil
	})

	return entries, err
}

func (database *Store) loadInboxSize() error {
	return database.inbox.Primary().Head().Each(database.db, func(entry kv.Entry[inboxRecord]) (bool, error) {
		database.addInbox(entry.Record.ProjectID, int64(entry.Record.Size))

		return true, nil
	})
}

// waitForPart takes ingestWrites for reading, waiting out a part at most
// AppendWait (startWaiting's bounds), else ErrCompacting or ctx's error.
func (database *Store) waitForPart(ctx context.Context, projectID int, size int64) error {
	if database.ingestWrites.TryRLock() {
		return nil
	}

	// A waiting envelope counts as ingest: the next part waits for quiet.
	database.lastAppend.Store(time.Now().UnixNano())

	ended, ok := database.startWaiting(projectID, size)

	if !ok {
		return ErrCompacting
	}

	defer database.stopWaiting(projectID, size)

	timer := time.NewTimer(database.AppendWait)

	defer timer.Stop()

	for !database.ingestWrites.TryRLock() {
		select {
		case <-ended:
			ended = database.partEnd()
		case <-timer.C:
			return ErrCompacting
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	return nil
}

// startWaiting counts an envelope waiting within AppendWaiters and
// AppendWaitBytes, a project at most half unless alone; ended closes when the parts end.
func (database *Store) startWaiting(projectID int, size int64) (ended <-chan struct{}, ok bool) {
	database.heldMutex.Lock()
	defer database.heldMutex.Unlock()

	own := database.waitingBy[projectID]

	if database.waiting >= database.AppendWaiters || database.waitingSize+size > database.AppendWaitBytes ||
		own > 0 && own+size > database.AppendWaitBytes/2 {
		return nil, false
	}

	database.waiting++
	database.waitingSize += size
	database.waitingBy[projectID] = own + size

	return database.partEndLocked(), true
}

// waitingBytes are the bodies waiting for a part.
func (database *Store) waitingBytes() int64 {
	database.heldMutex.Lock()
	defer database.heldMutex.Unlock()

	return database.waitingSize
}

func (database *Store) stopWaiting(projectID int, size int64) {
	database.heldMutex.Lock()
	defer database.heldMutex.Unlock()

	database.waiting--
	database.waitingSize -= size

	if database.waitingBy[projectID] -= size; database.waitingBy[projectID] == 0 {
		delete(database.waitingBy, projectID)
	}

	if database.waiting == 0 {
		database.heldDrained.Broadcast()
	}
}

// partEnd closes when the parts running now end; closed already when none runs.
func (database *Store) partEnd() <-chan struct{} {
	database.heldMutex.Lock()
	defer database.heldMutex.Unlock()

	return database.partEndLocked()
}

func (database *Store) partEndLocked() <-chan struct{} {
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

// holdIngest holds ingest's writes for a compaction part until release,
// first letting in the envelopes that waited for the part before.
func (database *Store) holdIngest() (release func()) {
	database.heldMutex.Lock()

	for database.waiting > 0 && database.heldParts == 0 {
		database.heldDrained.Wait()
	}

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

// HoldIngest holds ingest's writes as a compaction part does, until release (tests).
func (database *Store) HoldIngest() (release func()) { return database.holdIngest() }
