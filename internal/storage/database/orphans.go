package database

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/kv"
)

// Events and status changes whose issue is not stored: the cleanup's steps
// go by issue and never reach them. Only a deletion of an issue that left
// them behind makes them, a bug; so every deletion of an issue record leaves
// its ID in gone_issue (batchWriter.finish), and the orphan sweep of the
// database lane checks those IDs alone, apart from the cleanup: its cost
// follows the issues deleted since, never the issues stored.

// SweepOrphans deletes what the marks of deleted issues left, in batches, while
// ingest is quiet or once no sweep finished for config.OrphanSweepForcedAfter.
func (database *Store) SweepOrphans(ctx context.Context, logger *slog.Logger) error {
	var (
		position []byte
		found    CleanupCounts
	)

	forced := database.now().Sub(time.Unix(0, database.orphansSweptAt.Load())) >= config.OrphanSweepForcedAfter
	finished := false

	for !finished && ctx.Err() == nil && (forced || database.quiet()) {
		err := database.cleanupUpdate(func(writer *batchWriter) error {
			writer.counted = map[int]*CleanupCounts{}
			cursor := &cleanupCursor{batch: writer.batch, position: position, always: true, until: time.Now().Add(cleanupBatchTime)}

			var err error

			if finished, err = database.deleteOrphans(writer, cursor); err != nil {
				return err
			}

			position = cursor.position

			for _, counts := range writer.counted {
				found.Add(*counts)
			}

			return nil
		})

		if err != nil {
			return err
		}
	}

	if finished {
		database.orphansSweptAt.Store(database.now().UnixNano())
	}

	if found != (CleanupCounts{}) {
		logger.Warn("records of deleted issues removed, which only a bug leaves", "deleted", found.String())
	}

	return ctx.Err()
}

// goneIssue marks an issue deleted since the orphan step last ran.
type goneIssue struct {
	IssueID   string `json:"issue_id"`
	ProjectID int    `json:"project_id"`
}

// deleteOrphans is a batch of the sweep: of each marked issue still missing
// it deletes the status changes and events left, then its mark. An issue
// stored under the ID again keeps its records. Position: issue ID, the
// sequence of the next event in it.
func (database *Store) deleteOrphans(writer *batchWriter, cursor *cleanupCursor) (bool, error) {
	decoder := kv.Decode(cursor.position, 0)
	from, sequence := decoder.Text(), decoder.U64()
	query := database.goneIssues.Primary()

	if from != "" {
		query = query.From(kv.Text(from))
	}

	done := true

	err := query.Each(database.db, func(entry kv.Entry[goneIssue]) (bool, error) {
		gone := entry.Record

		if gone.IssueID != from {
			sequence = 0
		}

		if cursor.full() {
			cursor.position, done = kv.K(kv.Text(gone.IssueID), kv.U64(sequence)), false

			return false, nil
		}

		cursor.records++

		left, err := database.orphansOf(writer, cursor, gone, &sequence)

		if err != nil || left {
			cursor.position, done = kv.K(kv.Text(gone.IssueID), kv.U64(sequence)), false

			return false, err
		}

		_, err = database.goneIssues.DeleteKey(writer.batch, entry.Key)

		return err == nil, err
	})

	return done, err
}

// orphansOf deletes the status changes and events a missing issue left, its
// events from sequence on while the batch has room; left says some remain.
func (database *Store) orphansOf(writer *batchWriter, cursor *cleanupCursor, gone goneIssue, sequence *uint64) (bool, error) {
	_, err := database.issues.GetValue(database.db, kv.K(kv.Text(gone.IssueID)))

	switch {
	case err == nil:
		return false, nil
	case !errors.Is(err, kv.ErrNotFound):
		return false, err
	}

	err = database.status.Primary(kv.Text(gone.IssueID)).Each(database.db, func(entry kv.Entry[statusRecord]) (bool, error) {
		database.status.DeleteEntry(writer.batch, entry)
		writer.count(gone.ProjectID).StatusChanges++
		cursor.records++

		return true, nil
	})

	if err != nil {
		return false, err
	}

	left := false

	err = database.events.Primary(kv.Text(gone.IssueID)).From(kv.U64(*sequence)).Head().Each(database.db, func(entry kv.Entry[eventRecord]) (bool, error) {
		if cursor.full() {
			left = true

			return false, nil
		}

		writer.deleteEvent(entry)

		cursor.records++
		*sequence = entry.Record.Sequence + 1

		return true, nil
	})

	return left, err
}
