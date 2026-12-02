package database

import (
	"errors"
	"time"

	"github.com/devforth/exceptic/internal/storage/kv"
)

// olderEvent marks an event that is not its issue's newest stored one.
type olderEvent struct {
	Sequence  uint64 `json:"seq"`
	Rank      byte   `json:"rank"`
	ProjectID int    `json:"project_id"`
	IssueID   string `json:"issue_id"`
	Day       int32  `json:"day"`
}

func olderOf(event eventMeta) olderEvent {
	return olderEvent{Sequence: event.Sequence, Rank: levelRank(event.Level), ProjectID: event.ProjectID, IssueID: event.IssueID, Day: dayOf(event.ReceivedAt)}
}

// unmarkOlder deletes the mark of an event deleted, if it has one (an
// issue's newest has none), keeping the counters exact.
func (writer *batchWriter) unmarkOlder(event eventMeta) error {
	older := olderOf(event)
	_, err := writer.database.olderEvents.GetValue(writer.batch, kv.K(kv.U8(older.Rank), kv.U64(older.Sequence)))

	switch {
	case errors.Is(err, kv.ErrNotFound):
		return nil
	case err != nil:
		return err
	}

	return writer.database.olderEvents.Delete(writer.batch, older)
}

// markOlder marks the issue's newest stored event older, before a newer one
// is stored: the one stored earlier in the batch, else the stored newest.
func (writer *batchWriter) markOlder(issueID string) error {
	previous, found := writer.newest[issueID]

	if !found {
		entry, err := writer.database.events.Primary(kv.Text(issueID)).Newest().Head().First(writer.batch)

		switch {
		case errors.Is(err, kv.ErrNotFound):
			return nil
		case err != nil:
			return err
		}

		previous = olderOf(entry.Record.eventMeta)
	}

	return writer.database.olderEvents.Save(writer.batch, previous)
}

// fillOlderEvents marks the older events of issues stored before older_event,
// up to issues or cleanupBatchTime a batch, unsynced, so ingest's writes go
// in between; from olderKey's position. deleteOldestEvents waits for it.
func (database *Store) fillOlderEvents(_ *kv.DB, issues int) (bool, error) {
	if database.olderReady.Load() {
		return true, nil
	}

	done := false
	until := time.Now().Add(cleanupBatchTime)

	err := database.cleanupUpdate(func(writer *batchWriter) error {
		position, err := writer.batch.Get(database.olderKey)

		if err != nil && !errors.Is(err, kv.ErrNotFound) {
			return err
		}

		query := database.issues.Primary()

		if len(position) > 0 {
			query = query.From(kv.Text(string(position)))
		}

		last, count := "", 0

		err = query.Each(writer.batch, func(entry kv.Entry[issueRecord]) (bool, error) {
			if entry.Record.ID == string(position) {
				return true, nil
			}

			if count == issues || count > 0 && time.Now().After(until) {
				return false, nil
			}

			count++
			last = entry.Record.ID

			if entry.Record.Stored < 2 {
				return true, nil
			}

			return true, database.markIssueOlder(writer, entry.Record.ID)
		})

		if err != nil {
			return err
		}

		if done = count < issues && !time.Now().After(until); done {
			writer.batch.Put(database.olderKey, []byte(olderDone))

			return nil
		}

		writer.batch.Put(database.olderKey, []byte(last))

		return nil
	})

	if done && err == nil {
		database.olderReady.Store(true)
	}

	return done, err
}

// olderDone is olderKey's value once every issue is filled.
const olderDone = "\x00done"

// markIssueOlder marks every stored event of an issue but its newest.
func (database *Store) markIssueOlder(writer *batchWriter, issueID string) error {
	var events []olderEvent

	err := database.events.Primary(kv.Text(issueID)).Head().Each(writer.batch, func(entry kv.Entry[eventRecord]) (bool, error) {
		events = append(events, olderOf(entry.Record.eventMeta))

		return true, nil
	})

	for _, event := range events[:max(len(events)-1, 0)] {
		if err == nil {
			err = database.olderEvents.Save(writer.batch, event)
		}
	}

	return err
}

// loadOlder reads whether older_event is filled; a new database is from the start.
func (database *Store) loadOlder() error {
	if database.db.Fresh() {
		database.olderReady.Store(true)

		return database.db.Update(true, func(batch *kv.Batch) error {
			batch.Put(database.olderKey, []byte(olderDone))

			return nil
		})
	}

	value, err := database.db.Get(database.olderKey)

	if errors.Is(err, kv.ErrNotFound) {
		return nil
	}

	database.olderReady.Store(err == nil && string(value) == olderDone)

	return err
}

// issueStaleName marks that the issues' Stale counts only deletes; on a
// database from before, it held every rewrite and is taken off once.
const issueStaleName = "issue_stale_deletes"

func (database *Store) loadIssueStale() error {
	if _, err := database.db.Get(database.issueStaleKey); err == nil || !errors.Is(err, kv.ErrNotFound) {
		return err
	}

	if !database.db.Fresh() {
		if _, err := database.issues.TakeStale(database.db, database.issues.StaleMark(database.db)); err != nil {
			return err
		}
	}

	return database.db.Update(true, func(batch *kv.Batch) error {
		batch.Put(database.issueStaleKey, []byte{1})

		return nil
	})
}
