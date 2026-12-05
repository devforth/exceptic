package database

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/kv"
	"github.com/devforth/exceptic/internal/storage/store"
)

// deleteChunk is how many logs one batch of a project deletion removes.
const deleteChunk = 5000

// projectIDs: a project gets a random 8-digit id.
const (
	firstProjectID = 10_000_000
	projectIDRange = 90_000_000
)

// keepNone keeps "no level" (a set but empty list) apart from nil, "the default", through JSON.
func keepNone(project store.Project) store.Project {
	if project.LogLevels != nil && *project.LogLevels == nil {
		project.LogLevels = &[]string{}
	}

	return project
}

func (database *Store) ListProjects(context.Context) ([]store.Project, error) {
	return database.projects.Primary().All(database.db)
}

func (database *Store) GetProject(_ context.Context, id int) (store.Project, error) {
	if id < 1 || id > config.MaxProjectID {
		return store.Project{}, store.ErrNotFound
	}

	project, err := database.projects.Get(database.db, projectKey(id))

	return project, notFound(err)
}

// projectConflict turns a taken name or key into ErrProjectConflict.
func projectConflict(err error) error {
	if conflict := (kv.ErrConflict{}); errors.As(err, &conflict) {
		return fmt.Errorf("%w: %s", store.ErrProjectConflict, conflict.Index)
	}

	return err
}

// CreateProject adds a project with a random 8-digit id no record or marker holds (one of
// 90M, so reuse after a purge is negligible); a limited owner (ownerID, "" none) gets it at once.
func (database *Store) CreateProject(_ context.Context, project store.Project, now time.Time, ownerID string) (int, error) {
	project.CreatedAt = now.UTC()

	err := database.db.Update(true, func(batch *kv.Batch) error {
		for {
			number, err := rand.Int(rand.Reader, big.NewInt(projectIDRange))

			if err != nil {
				return err
			}

			project.ID = firstProjectID + int(number.Int64())

			taken, err := database.projects.Has(batch, projectKey(project.ID))

			if err != nil {
				return err
			}

			if !taken && !database.goneProjects[project.ID] {
				break
			}
		}

		if err := projectConflict(database.projects.Insert(batch, keepNone(project))); err != nil {
			return err
		}

		if ownerID == "" {
			return nil
		}

		return database.addProjectToUser(batch, ownerID, project.ID)
	})

	return project.ID, err
}

// UpdateProject saves the settings of a project.
func (database *Store) UpdateProject(_ context.Context, project store.Project) error {
	return database.changeProject(project.ID, func(_ *kv.Batch, stored *store.Project) error {
		// The key changes only by RotateProjectKey, the pause
		// only by SetProjectPaused, so a save of settings read before cannot undo them.
		project.CreatedAt, project.PublicKey, project.KeyChangedAt, project.Paused = stored.CreatedAt, stored.PublicKey, stored.KeyChangedAt, stored.Paused
		*stored = keepNone(project)

		return nil
	})
}

func (database *Store) SetProjectPaused(_ context.Context, id int, paused bool) error {
	return database.changeProject(id, func(_ *kv.Batch, project *store.Project) error {
		project.Paused = paused

		return nil
	})
}

func (database *Store) RotateProjectKey(_ context.Context, id int, key string, now time.Time) error {
	return database.changeProject(id, func(batch *kv.Batch, project *store.Project) error {
		at := now.UTC()
		project.PublicKey, project.KeyChangedAt = key, &at

		// The project is connected again by the first request with the new key.
		return database.forgetContact(batch, id)
	})
}

// changeProject reads a stored project, changes it and saves it in one
// batch; a deleted one is ErrNotFound.
func (database *Store) changeProject(id int, change func(batch *kv.Batch, project *store.Project) error) error {
	return database.db.Update(true, func(batch *kv.Batch) error {
		project, err := database.liveProject(batch, id)

		if err != nil {
			return err
		}

		if err := change(batch, &project); err != nil {
			return err
		}

		return projectConflict(database.projects.Save(batch, project))
	})
}

// liveProject reads a project that is not deleted; ErrNotFound otherwise.
func (database *Store) liveProject(reader kv.Reader, id int) (store.Project, error) {
	project, err := database.projects.Get(reader, projectKey(id))

	if err == nil && project.DeletedAt != nil {
		err = kv.ErrNotFound
	}

	return project, notFound(err)
}

// withoutDeleted leaves out of a user's or connection's projects one deleted after the
// services checked them, in the batch that saves them; used only inside updates.
func (database *Store) withoutDeleted(projectIDs []int) []int {
	return slices.DeleteFunc(slices.Clone(projectIDs), func(id int) bool { return database.goneProjects[id] })
}

// forgetContact deletes the project's first contact, in the batch and in memory after it.
func (database *Store) forgetContact(batch *kv.Batch, id int) error {
	if err := database.contacts.Delete(batch, projectTime{ProjectID: id}); err != nil {
		return err
	}

	batch.AfterWrite(func() {
		database.contactsMutex.Lock()
		delete(database.contacted, id)
		database.contactsMutex.Unlock()
	})

	return nil
}

// AddProjects stores projects with their own ids and keys, those not stored
// yet, for tests only (projects are added by CreateProject).
func (database *Store) AddProjects(_ context.Context, now time.Time, projects ...store.Project) error {
	return database.db.Update(true, func(batch *kv.Batch) error {
		for _, project := range projects {
			if stored, err := database.projects.Has(batch, projectKey(project.ID)); err != nil || stored {
				if err != nil {
					return err
				}

				continue
			}

			project.CreatedAt = now.UTC()

			if err := projectConflict(database.projects.Insert(batch, keepNone(project))); err != nil {
				return fmt.Errorf("project %d %q: %w", project.ID, project.Name, err)
			}
		}

		return nil
	})
}

// projectPurge marks a deleted project whose data is still to delete. Kept: its record waits
// (restorable until Started); markers stored before have no record and purge at once.
type projectPurge struct {
	ProjectID   int              `json:"project_id"`
	Kept        bool             `json:"kept,omitempty"`
	Started     bool             `json:"started,omitempty"`
	Users       []string         `json:"users,omitempty"`
	Connections []heldConnection `json:"connections,omitempty"`
}

// PurgesStarted implements store.Store.
func (database *Store) PurgesStarted(context.Context) (map[int]bool, error) {
	started := map[int]bool{}

	err := database.purges.Primary().Each(database.db, func(entry kv.Entry[projectPurge]) (bool, error) {
		if entry.Record.Started {
			started[entry.Record.ProjectID] = true
		}

		return true, nil
	})

	return started, err
}

func (database *Store) loadPurges() error {
	return database.purges.Primary().Each(database.db, func(entry kv.Entry[projectPurge]) (bool, error) {
		database.goneProjects[entry.Record.ProjectID] = true

		return true, nil
	})
}

// projectTime is a time of a project: its first contact (a request with its
// key, of any kind: the project is connected) or its last drop notice.
type projectTime struct {
	ProjectID int       `json:"project_id"`
	At        time.Time `json:"at"`
}

func projectTimes(reader kv.Reader, collection *kv.Collection[projectTime]) (map[int]time.Time, error) {
	times := map[int]time.Time{}

	err := collection.Primary().Each(reader, func(entry kv.Entry[projectTime]) (bool, error) {
		times[entry.Record.ProjectID] = entry.Record.At

		return true, nil
	})

	return times, err
}

func (database *Store) loadContacts() error {
	contacted, err := projectTimes(database.db, database.contacts)

	if err != nil {
		return err
	}

	database.contacted = contacted

	return nil
}

// FirstContact is when the project first sent a request with its key; ok is
// false before that.
func (database *Store) FirstContact(projectID int) (at time.Time, ok bool) {
	database.contactsMutex.RLock()

	defer database.contactsMutex.RUnlock()

	at, ok = database.contacted[projectID]

	return at, ok
}

// MarkContact records the project's first contact at at, once: when it is
// known in memory nothing is written. key is the one the request came with:
// a key the stored project no longer has (a DSN reset meanwhile) writes nothing.
func (database *Store) MarkContact(projectID int, key string, at time.Time) (written bool, err error) {
	if _, known := database.FirstContact(projectID); known {
		return false, nil
	}

	err = database.db.Update(true, func(batch *kv.Batch) error {
		// Updates run one at a time (RotateProjectKey too): another may have marked it meanwhile.
		if _, known := database.FirstContact(projectID); known || database.goneProjects[projectID] {
			return nil
		}

		stored, err := database.projects.Get(batch, projectKey(projectID))

		switch {
		case errors.Is(err, kv.ErrNotFound):
			return nil
		case err != nil:
			return err
		case stored.PublicKey != key:
			return nil
		}

		contact := projectTime{ProjectID: projectID, At: at.UTC()}
		written = true

		batch.AfterWrite(func() {
			database.contactsMutex.Lock()
			database.contacted[projectID] = contact.At
			database.contactsMutex.Unlock()
		})

		return database.contacts.Save(batch, contact)
	})

	return written && err == nil, err
}

// DropNotices are when each project's dropped data was last notified: one notice a day, across restarts.
func (database *Store) DropNotices() (map[int]time.Time, error) {
	return projectTimes(database.db, database.dropNotices)
}

// MarkDropNotice records that a project's dropped data was notified at at.
func (database *Store) MarkDropNotice(projectID int, at time.Time) error {
	return database.db.Update(false, func(batch *kv.Batch) error {
		if database.goneProjects[projectID] {
			return nil
		}

		return database.dropNotices.Save(batch, projectTime{ProjectID: projectID, At: at.UTC()})
	})
}

// DroppedTotals are the stored totals of dropped data by project.
func (database *Store) DroppedTotals(_ context.Context) (map[int]store.DroppedTotal, error) {
	totals := map[int]store.DroppedTotal{}

	err := database.dropped.Primary().Each(database.db, func(entry kv.Entry[store.DroppedTotal]) (bool, error) {
		totals[entry.Record.ProjectID] = entry.Record

		return true, nil
	})

	return totals, err
}

// AddDropped adds what was dropped since the last call to the stored totals,
// in one batch; a project deleted meanwhile is left out.
func (database *Store) AddDropped(_ context.Context, totals []store.DroppedTotal) error {
	return database.db.Update(false, func(batch *kv.Batch) error {
		for _, newer := range totals {
			_, err := database.liveProject(batch, newer.ProjectID)

			if errors.Is(err, store.ErrNotFound) {
				continue
			}

			if err != nil {
				return err
			}

			stored, err := database.dropped.Get(batch, projectKey(newer.ProjectID))

			if err := notFoundIsNil(err); err != nil {
				return err
			}

			stored.ProjectID = newer.ProjectID

			if err := database.dropped.Save(batch, stored.Plus(newer)); err != nil {
				return err
			}
		}

		return nil
	})
}

// DeleteProject marks the project deleted (DSN refused, nothing more stored, name free) and takes it
// out of connections and users' access in one batch, remembered in its marker for RestoreProject.
func (database *Store) DeleteProject(_ context.Context, id int) error {
	return database.db.Update(true, func(batch *kv.Batch) error {
		project, err := database.liveProject(batch, id)

		if err != nil {
			return err
		}

		at := database.now().UTC()
		project.DeletedAt = &at

		if err := database.projects.Save(batch, project); err != nil {
			return err
		}

		purge := projectPurge{ProjectID: id, Kept: true}

		if purge.Users, err = database.dropProjectFromUsers(batch, id); err != nil {
			return err
		}

		if purge.Connections, err = database.dropProjectFromConnections(batch, id); err != nil {
			return err
		}

		batch.AfterWrite(func() { database.goneProjects[id] = true })

		return database.purges.Save(batch, purge)
	})
}

// RestoreProject undoes a delete in one batch until its purge starts: live again, renamed unless
// name is "", back with the users and connections its delete took it from.
func (database *Store) RestoreProject(_ context.Context, id int, name string) error {
	return database.db.Update(true, func(batch *kv.Batch) error {
		purge, err := database.purges.Get(batch, projectKey(id))

		switch {
		case err != nil || !purge.Kept:
			return notFound(cmp.Or(err, kv.ErrNotFound))
		case purge.Started:
			return store.ErrPurgeStarted
		}

		project, err := database.projects.Get(batch, projectKey(id))

		if err != nil || project.DeletedAt == nil {
			return notFound(cmp.Or(err, kv.ErrNotFound))
		}

		project.DeletedAt, project.Name = nil, cmp.Or(name, project.Name)

		if err := projectConflict(database.projects.Save(batch, project)); err != nil {
			return err
		}

		if err := database.returnProjectToUsers(batch, id, purge.Users); err != nil {
			return err
		}

		if err := database.returnProjectToConnections(batch, id, purge.Connections); err != nil {
			return err
		}

		batch.AfterWrite(func() { delete(database.goneProjects, id) })

		_, err = database.purges.DeleteKey(batch, projectKey(id))

		return err
	})
}

// OnProjectPurged tells purged of every project purged, after its last
// batch; set before the lane starts.
func (database *Store) OnProjectPurged(purged func(id int)) { database.projectPurged = purged }

// PurgeProjects purges the projects deleted config.DeletedProjectKeep ago and finishes every
// purge started; one stopped (ctx, a restart) goes on at the next call.
func (database *Store) PurgeProjects(ctx context.Context) error {
	purges, err := database.purges.Primary().All(database.db)

	if err != nil {
		return err
	}

	freed := false

	for _, purge := range purges {
		deleted, err := database.purgeProject(ctx, purge.ProjectID, false)
		freed = freed || deleted

		if err != nil {
			return err
		}
	}

	if !freed {
		return nil
	}

	// Not under ingest: compactStale takes what is left once it is over its share.
	_, err = database.compact(false, database.logs, database.events)

	return err
}

// startPurge marks a due purge Started (now: whatever its time) in the batch that checks it, so
// a restore cannot meet it halfway; it says whether the purge goes on.
func (database *Store) startPurge(id int, now bool) (bool, error) {
	due := false

	err := database.db.Update(true, func(batch *kv.Batch) error {
		purge, err := database.purges.Get(batch, projectKey(id))

		if errors.Is(err, kv.ErrNotFound) {
			return nil
		}

		if err != nil || !purge.Kept || purge.Started {
			due = err == nil

			return err
		}

		project, err := database.projects.Get(batch, projectKey(id))

		if err != nil || project.DeletedAt == nil {
			return notFoundIsNil(err)
		}

		if !now && database.now().Before(project.DeletedAt.Add(config.DeletedProjectKeep)) {
			return nil
		}

		purge.Started, due = true, true

		return database.purges.Save(batch, purge)
	})

	return due && err == nil, err
}

// purgeProject deletes a due project's issues, events and logs in batches, the rest in the last
// (forgetProject); it reports whether it deleted anything, which leaves bytes to compact.
func (database *Store) purgeProject(ctx context.Context, id int, now bool) (bool, error) {
	if due, err := database.startPurge(id, now); err != nil || !due {
		return false, err
	}

	freed, purged := false, false

	// The project's issues by the index, in chunks that DeleteIssues spreads over batches.
	for ctx.Err() == nil {
		var issueIDs []string

		err := database.walkIssues(ctx, store.IssueFilter{ProjectIDs: []int{id}, Sort: store.SortLastSeenAsc}, func(issue issueRecord) bool {
			issueIDs = append(issueIDs, issue.ID)

			return len(issueIDs) < cleanupChunk
		})

		if err != nil {
			return freed, err
		}

		if len(issueIDs) == 0 {
			break
		}

		if _, err := database.DeleteIssues(ctx, issueIDs); err != nil {
			return freed, err
		}

		freed = true
	}

	// Each chunk goes on after the last log deleted, so no walk passes deleted keys again.
	logs := database.logs.By("project", kv.U32(uint32(id))).Head()

	for ctx.Err() == nil {
		deleted := 0

		err := database.update(func(writer *batchWriter) error {
			err := logs.Limit(deleteChunk).Each(database.db, func(entry kv.Entry[logRecord]) (bool, error) {
				database.logs.DeleteEntry(writer.batch, entry)
				logs = database.logs.By("project", kv.U32(uint32(id))).From(kv.U8(levelRank(entry.Record.Level)), kv.U64(entry.Record.Sequence+1)).Head()
				deleted++

				return true, nil
			})

			if err != nil || deleted == deleteChunk {
				return err
			}

			purged = true

			return database.forgetProject(writer.batch, id)
		})

		freed = freed || deleted > 0

		if err != nil || deleted < deleteChunk {
			if err == nil && purged && database.projectPurged != nil {
				database.projectPurged(id)
			}

			return freed, err
		}
	}

	return freed, ctx.Err()
}

// forgetProject deletes what is left of a purged project: its marker,
// record, contact, drop notice and dropped totals.
func (database *Store) forgetProject(batch *kv.Batch, id int) error {
	if _, err := database.purges.DeleteKey(batch, projectKey(id)); err != nil {
		return err
	}

	// A marker stored before Kept has no record left; a live one is never deleted here.
	project, err := database.projects.Get(batch, projectKey(id))

	if err == nil && project.DeletedAt != nil {
		err = database.projects.Delete(batch, project)
	}

	if err := notFoundIsNil(err); err != nil {
		return err
	}

	if err := database.forgetContact(batch, id); err != nil {
		return err
	}

	if err := database.dropNotices.Delete(batch, projectTime{ProjectID: id}); err != nil {
		return err
	}

	return database.dropped.Delete(batch, store.DroppedTotal{ProjectID: id})
}
