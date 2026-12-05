package database

import (
	"errors"
	"fmt"
	"maps"

	"github.com/devforth/exceptic/internal/storage/kv"
	"github.com/devforth/exceptic/internal/storage/store"
)

// Verify checks the index keys of every collection, the byte counters and the
// event counts of issues, and finds events and status changes of no issue; it reads everything.
func (database *Store) Verify() ([]string, error) {
	problems, err := database.schema.Check(database.db)

	if err != nil {
		return problems, err
	}

	counted, groups, err := database.schema.Counted(database.db)

	if err != nil {
		return problems, err
	}

	if stored := database.db.Counters(); !maps.Equal(stored, counted) {
		problems = append(problems, fmt.Sprintf("byte counters %v, records take %v", stored, counted))
	}

	if stored := database.db.Groups(); !maps.Equal(stored, groups) {
		problems = append(problems, fmt.Sprintf("project byte counters %v, records take %v", stored, groups))
	}

	tallies, err := database.db.CheckTallies()

	if err != nil {
		return problems, err
	}

	problems = append(problems, tallies...)

	countedEvents := 0

	// Issue by issue as stored, none held at once.
	err = database.issues.Primary().Each(database.db, func(entry kv.Entry[issueRecord]) (bool, error) {
		issue := entry.Record
		stored, _, err := database.events.Primary(kv.Text(issue.ID)).Count(database.db, 0)

		if err != nil {
			return false, err
		}

		days := 0

		for _, entry := range issue.EventDays {
			days += entry.Count
		}

		if stored != issue.Stored || days != issue.Stored {
			problems = append(problems, fmt.Sprintf("issue %s counts %d events (%d by day), %d stored", issue.ID, issue.Stored, days, stored))
		}

		countedEvents += stored

		return true, nil
	})

	if err != nil {
		return problems, err
	}

	if events, _, err := database.events.Primary().Count(database.db, 0); err != nil {
		return problems, err
	} else if events != countedEvents {
		problems = append(problems, fmt.Sprintf("%d events stored, %d of them belong to an issue", events, countedEvents))
	}

	if database.olderReady.Load() {
		older, err := database.verifyOlder()
		problems = append(problems, older...)

		if err != nil {
			return problems, err
		}
	}

	err = database.status.Primary().Each(database.db, func(entry kv.Entry[statusRecord]) (bool, error) {
		if _, err := database.issues.GetValue(database.db, kv.K(kv.Text(entry.Record.IssueID))); errors.Is(err, kv.ErrNotFound) {
			problems = append(problems, fmt.Sprintf("status change %x of missing issue %s", entry.Key, entry.Record.IssueID))
		}

		return true, nil
	})

	if err != nil {
		return problems, err
	}

	purges, err := database.verifyPurges()

	return append(problems, purges...), err
}

// verifyPurges: a deleted project has a kept marker and the other way round, an old marker
// no record, and no user or connection lists a deleted project.
func (database *Store) verifyPurges() ([]string, error) {
	var problems []string

	deleted := map[int]bool{}

	err := database.projects.Primary().Each(database.db, func(entry kv.Entry[store.Project]) (bool, error) {
		if entry.Record.DeletedAt == nil {
			return true, nil
		}

		deleted[entry.Record.ID] = true
		purge, err := database.purges.Get(database.db, projectKey(entry.Record.ID))

		if err == nil && !purge.Kept {
			err = kv.ErrNotFound
		}

		if errors.Is(err, kv.ErrNotFound) {
			problems = append(problems, fmt.Sprintf("deleted project %d has no kept purge marker", entry.Record.ID))
		}

		return true, notFoundIsNil(err)
	})

	if err != nil {
		return problems, err
	}

	err = database.purges.Primary().Each(database.db, func(entry kv.Entry[projectPurge]) (bool, error) {
		_, err := database.projects.Get(database.db, projectKey(entry.Record.ProjectID))

		switch {
		case err != nil && !errors.Is(err, kv.ErrNotFound):
			return false, err
		case entry.Record.Kept && !deleted[entry.Record.ProjectID]:
			problems = append(problems, fmt.Sprintf("purge marker of project %d, which is not deleted", entry.Record.ProjectID))
		case !entry.Record.Kept && err == nil:
			problems = append(problems, fmt.Sprintf("purge marker stored before kept records of project %d, which has a record", entry.Record.ProjectID))
		}

		return true, nil
	})

	if err != nil {
		return problems, err
	}

	err = database.users.Primary().Each(database.db, func(entry kv.Entry[userRecord]) (bool, error) {
		for _, id := range entry.Record.Access.ProjectIDs {
			if deleted[id] {
				problems = append(problems, fmt.Sprintf("user %s has deleted project %d", entry.Record.ID, id))
			}
		}

		return true, nil
	})

	if err != nil {
		return problems, err
	}

	err = database.connections.Primary().Each(database.db, func(entry kv.Entry[connectionRecord]) (bool, error) {
		for _, id := range entry.Record.ProjectIDs {
			if deleted[id] {
				problems = append(problems, fmt.Sprintf("connection %s has deleted project %d", entry.Record.ID, id))
			}
		}

		return true, nil
	})

	return problems, err
}

// verifyOlder checks that older_event holds every stored event but each
// issue's newest, and nothing else.
func (database *Store) verifyOlder() ([]string, error) {
	var problems []string

	want := map[uint64]bool{}

	err := database.issues.Primary().Each(database.db, func(entry kv.Entry[issueRecord]) (bool, error) {
		var sequences []uint64

		err := database.events.Primary(kv.Text(entry.Record.ID)).Head().Each(database.db, func(event kv.Entry[eventRecord]) (bool, error) {
			sequences = append(sequences, event.Record.Sequence)

			return true, nil
		})

		for _, sequence := range sequences[:max(len(sequences)-1, 0)] {
			want[sequence] = true
		}

		return true, err
	})

	if err != nil {
		return problems, err
	}

	err = database.olderEvents.Primary().Each(database.db, func(entry kv.Entry[olderEvent]) (bool, error) {
		if !want[entry.Record.Sequence] {
			problems = append(problems, fmt.Sprintf("older event %d of issue %s is no older stored event", entry.Record.Sequence, entry.Record.IssueID))
		}

		delete(want, entry.Record.Sequence)

		return true, nil
	})

	for sequence := range want {
		problems = append(problems, fmt.Sprintf("stored event %d with a newer one is not marked older", sequence))
	}

	return problems, err
}
