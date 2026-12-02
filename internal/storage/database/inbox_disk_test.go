package database

import (
	"time"

	"github.com/devforth/exceptic/internal/storage/kv"
)

// appendOnDisk writes an entry into the inbox collection, as servers before
// the inbox in memory did: what tests of an upgraded database and of the inbox's files need.
func (database *Store) appendOnDisk(projectID int, received time.Time, body []byte) (InboxEntry, error) {
	sequence, err := database.db.Next()

	if err != nil {
		return InboxEntry{}, err
	}

	entry := InboxEntry{Sequence: sequence, ProjectID: projectID, Received: received.UTC(), Size: inboxHeader + len(body)}
	batch := kv.NewBatch(database.db.Engine)

	if err := database.inbox.Insert(batch, inboxRecord{InboxEntry: entry, Body: body}); err != nil {
		return InboxEntry{}, err
	}

	if err := database.db.Write(batch, false); err != nil {
		return InboxEntry{}, err
	}

	database.diskInbox.Add(int64(entry.Size))

	return entry, nil
}
