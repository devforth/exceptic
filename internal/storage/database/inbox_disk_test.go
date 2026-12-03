package database

import (
	"math"
	"time"
)

// appendOnDisk keeps an entry in the inbox collection, as when memory is full or a stop spilled it.
func (database *Store) appendOnDisk(projectID int, received time.Time, body []byte) (InboxEntry, error) {
	return database.AppendWithin(projectID, received, body, InboxLimit{Total: -1, Disk: math.MaxInt64, Own: math.MaxInt64})
}
