package services

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/projects"
	"github.com/devforth/exceptic/internal/storage/store"
)

// Projects answers what the catalog shows about projects: names, DSNs,
// colors, unresolved issues and the storage used.
type Projects struct {
	store     store.Store
	registry  *projects.Registry
	recording config.Recording
	retention config.Retention
	dropped   DropCounter
}

func newProjects(database store.Store, registry *projects.Registry, settings *config.Config, dropped DropCounter) *Projects {
	return &Projects{store: database, registry: registry, recording: settings.Recording, retention: settings.Retention, dropped: dropped}
}

// List gives the current projects (a config.ProjectList).
func (service *Projects) List() config.Projects {
	return service.registry.List()
}

// Named gives the projects whose data may be shown: the current ones, then the deleted.
func (service *Projects) Named() config.Projects {
	return service.registry.Named()
}

// Visible gives the current projects within access.
func (service *Projects) Visible(access store.Access) config.Projects {
	return access.Visible(service.List())
}

// RecordedLogLevels are the log levels project records, highest first.
func (service *Projects) RecordedLogLevels(project config.Project) []string {
	return service.recording.RecordedLogLevels(project.LogLevels)
}

// ColorsByName is the shown color of every project within access, by name.
func (service *Projects) ColorsByName(access store.Access) map[string]string {
	colors := map[string]string{}

	for _, project := range service.Visible(access) {
		colors[project.Name] = project.Color
	}

	return colors
}

// Get reads a project with its settings; store.ErrNotFound when missing,
// ErrHidden outside access.
func (service *Projects) Get(ctx context.Context, access store.Access, id int) (store.Project, error) {
	if err := service.Check(access, id); err != nil {
		return store.Project{}, err
	}

	return service.registry.Get(ctx, id)
}

// Check: the project exists (store.ErrNotFound) and is within access (ErrHidden).
func (service *Projects) Check(access store.Access, id int) error {
	switch _, ok := service.List().ByID(id); {
	case !ok:
		return Missing("project", strconv.Itoa(id))
	case !access.Sees(id):
		return Hidden("project", strconv.Itoa(id))
	default:
		return nil
	}
}

// Find is the project of a name or ID among every project: store.ErrNotFound
// when there is none, ErrHidden outside access. The refusals name it as given.
func (service *Projects) Find(access store.Access, nameOrID string) (config.Project, error) {
	project, ok := service.List().Find(strings.TrimSpace(nameOrID))

	switch {
	case !ok:
		return project, Missing("project", strconv.Quote(nameOrID)+" (see list_projects)")
	case !access.Sees(project.ID):
		return project, Hidden("project", strconv.Quote(nameOrID))
	default:
		return project, nil
	}
}

// diskShareProblem: a user may change the rest of a project's settings.
const diskShareProblem = "Only an admin changes the disk share."

// Save applies change to project and stores it as viewer: a new one when
// its ID is 0 (it joins a limited viewer's access), the stored one
// otherwise (ErrHidden outside viewer's access). A taken name is
// ErrConflict, a Refusal at its field.
// It returns the project as changed (with its id once saved) and the
// field errors when nothing was saved.
func (service *Projects) Save(ctx context.Context, viewer store.User, change ProjectChange, project store.Project) (store.Project, Problems, error) {
	if project.ID != 0 && !viewer.ProjectAccess().Sees(project.ID) {
		return project, nil, Hidden("project", strconv.Itoa(project.ID))
	}

	// A new project's id is random, so its palette color is not known yet:
	// the color its form showed is stored as chosen.
	paletteColor := ""

	if project.ID != 0 {
		paletteColor = service.Color(store.Project{ID: project.ID})
	}

	share := project.Share()
	problems := applyProjectChange(change, &project, service.recording, paletteColor)
	access := viewer.ProjectAccess()

	if len(problems) > 0 {
		return project, problems, nil
	}

	// The disk share divides the space every project shares: an admin's.
	if project.Share() != share && !viewer.CanAdminister() {
		return project, nil, Refusal{Kind: ErrForbidden, Problems: Problems{"disk_share": diskShareProblem}}
	}

	var err error

	if project.ID == 0 {
		project.ID, err = service.registry.Create(ctx, project, viewer.ID)
	} else {
		err = service.registry.Update(ctx, project)
	}

	if errors.Is(err, store.ErrProjectConflict) {
		return project, nil, Refusal{Kind: ErrConflict, Problems: Problems{"name": service.nameProblem(access, project.Name)}}
	}

	return project, nil, err
}

// nameProblem says a name is taken without telling of a project outside access.
func (service *Projects) nameProblem(access store.Access, name string) string {
	if other, ok := service.List().Find(name); ok && access.Sees(other.ID) {
		return "Another project already has this name."
	}

	return "This name cannot be used."
}

// SetPaused pauses or resumes recording a project within access.
func (service *Projects) SetPaused(ctx context.Context, access store.Access, id int, paused bool) error {
	if err := service.Check(access, id); err != nil {
		return err
	}

	return service.registry.SetPaused(ctx, id, paused)
}

// ResetKey replaces the DSN key of a project within access; the apps using
// the old DSN are refused from now on.
func (service *Projects) ResetKey(ctx context.Context, access store.Access, id int) error {
	if err := service.Check(access, id); err != nil {
		return err
	}

	return service.registry.RotateKey(ctx, id)
}

// Delete removes a project with its data.
func (service *Projects) Delete(ctx context.Context, access store.Access, id int) error {
	if err := service.Check(access, id); err != nil {
		return err
	}

	return service.registry.Delete(ctx, id)
}

// Name is a project's name as store.ProjectName labels it: "name (deleted)" until the purge.
func (service *Projects) Name(projectID int) string {
	project, ok := service.named(projectID)

	return store.ProjectName(projectID, project.Name, ok, project.Deleted)
}

// named is a current or deleted project by id.
func (service *Projects) named(projectID int) (config.Project, bool) {
	if project, ok := service.registry.List().ByID(projectID); ok {
		return project, true
	}

	return service.registry.Deleted().ByID(projectID)
}

// FindWithData is Find for the filters of data lists, a deleted project
// too (FindDeleted).
func (service *Projects) FindWithData(access store.Access, nameOrID string) (config.Project, error) {
	project, err := service.Find(access, nameOrID)

	if !errors.Is(err, store.ErrNotFound) {
		return project, err
	}

	deleted, ok := service.FindDeleted(nameOrID)

	switch {
	case !ok:
		return project, err
	case !access.Sees(deleted.ID):
		return deleted, Hidden("project", strconv.Quote(nameOrID))
	default:
		return deleted, nil
	}
}

// FindDeleted is the deleted project of an ID, name or label ("name
// (deleted)"); of two with one name, the newest deletion.
func (service *Projects) FindDeleted(nameOrID string) (config.Project, bool) {
	nameOrID = strings.TrimSpace(nameOrID)

	for _, project := range service.registry.Deleted() {
		if strconv.Itoa(project.ID) == nameOrID || project.Name == nameOrID || service.Name(project.ID) == nameOrID {
			return project, true
		}
	}

	return config.Project{}, false
}

// Restore undoes the delete of a project, renamed unless name is "". A
// taken name is ErrConflict at the name field; a purge started, ErrConflict.
func (service *Projects) Restore(ctx context.Context, id int, name string) (store.Project, Problems, error) {
	name = strings.TrimSpace(name)

	if name != "" && !config.ValidProjectName(name) {
		return store.Project{}, Problems{"name": projectNameProblem}, nil
	}

	err := service.registry.Restore(ctx, id, name)

	switch {
	case errors.Is(err, store.ErrProjectConflict):
		return store.Project{}, nil, Refusal{Kind: ErrConflict, Problems: Problems{"name": "A project took this name meanwhile: choose another."}}
	case errors.Is(err, store.ErrNotFound):
		return store.Project{}, nil, Missing("deleted project", strconv.Itoa(id)+" (see list_deleted_projects)")
	case errors.Is(err, store.ErrPurgeStarted):
		return store.Project{}, nil, Reason{Kind: ErrConflict, Text: "project " + strconv.Itoa(id) + " is being purged: it can no longer be restored"}
	case err != nil:
		return store.Project{}, nil, err
	}

	project, err := service.registry.Get(ctx, id)

	return project, nil, err
}

// DeletedProject is a deleted project until its purge.
type DeletedProject struct {
	Project store.Project
	// PurgeAt is when its data goes, unless the cleanup by size takes it first.
	PurgeAt time.Time
	// Bytes is its data on disk (store.ProjectUsage.OnDisk).
	Bytes int64
}

// Deleted lists the deleted projects still restorable (no purge started), the newest deletion
// first: an admin's list.
func (service *Projects) Deleted(ctx context.Context) ([]DeletedProject, error) {
	listed := service.registry.Deleted()
	deleted := make([]DeletedProject, 0, len(listed))

	if len(listed) == 0 {
		return deleted, nil
	}

	started, err := service.store.PurgesStarted(ctx)

	if err != nil {
		return nil, err
	}

	ids := make([]int, 0, len(listed))

	for _, project := range listed {
		if !started[project.ID] {
			ids = append(ids, project.ID)
		}
	}

	usage, err := service.store.ProjectUsage(ctx, ids)

	if err != nil {
		return nil, err
	}

	for _, id := range ids {
		project, err := service.registry.Get(ctx, id)

		// Purged meanwhile.
		if errors.Is(err, store.ErrNotFound) || err == nil && project.DeletedAt == nil {
			continue
		}

		if err != nil {
			return nil, err
		}

		deleted = append(deleted, DeletedProject{Project: project, PurgeAt: project.DeletedAt.Add(config.DeletedProjectKeep), Bytes: usage.OnDisk[id]})
	}

	return deleted, nil
}

// Color is the color a project shows: its own, or the palette color of
// its id (for a new project, the next one after the existing ids).
func (service *Projects) Color(project store.Project) string {
	if project.ID == 0 {
		for _, existing := range service.registry.List() {
			project.ID = max(project.ID, existing.ID)
		}

		project.ID++
	}

	return projects.ConfigOf(project).Color
}

// UnresolvedCounts gives the number of unresolved issues of each project
// within access, by id.
func (service *Projects) UnresolvedCounts(ctx context.Context, access store.Access) (map[int]int, error) {
	counts, err := service.store.UnresolvedCounts(ctx)

	maps.DeleteFunc(counts, func(id, _ int) bool { return !access.Sees(id) })

	return counts, err
}

// DroppedTotals are what ingest dropped of the projects within access in
// their current streaks, those not saved yet included; none for a project without one.
func (service *Projects) DroppedTotals(ctx context.Context, access store.Access) (map[int]store.DroppedTotal, error) {
	stored, err := service.store.DroppedTotals(ctx)

	if err != nil {
		return nil, err
	}

	if service.dropped != nil {
		for projectID, unsaved := range service.dropped.Unsaved() {
			total := stored[projectID]
			total.ProjectID = projectID
			stored[projectID] = total.Plus(unsaved)
		}
	}

	now := time.Now()

	maps.DeleteFunc(stored, func(projectID int, total store.DroppedTotal) bool {
		return !access.Sees(projectID) || total.At(now).Last.IsZero()
	})

	return stored, nil
}

// Storage is how much the database holds and how the cleanup keeps it under the limit.
type Storage struct {
	// UsedBytes is the data the database holds, as the cleanup measures it
	// (store.ProjectUsage.Live).
	UsedBytes int64 `json:"used_bytes"`
	// Used and Limit are the sizes as the server writes them (config.FormatSize).
	Used       string `json:"used"`
	LimitBytes int64  `json:"limit_bytes"` // 0: no size limit
	Limit      string `json:"limit"`
	Percent    int    `json:"percent"` // of the limit
	// FilesBytes is what the files take: also the ingest queue, the write
	// journal and deleted records until their next compaction.
	FilesBytes int64  `json:"files_bytes"`
	Files      string `json:"files"`
	// The cleanup starts at CleanupStartPercent of the limit and deletes down to CleanupStopPercent.
	CleanupStartPercent int `json:"cleanup_start_percent"`
	CleanupStopPercent  int `json:"cleanup_stop_percent"`
	// Projects are the parts of UsedBytes of the current projects the
	// viewer sees, in list order; Other is the rest (the projects not seen,
	// users, sessions, settings, history, data of deleted projects).
	Projects   []ProjectStorage `json:"-"`
	OtherBytes int64            `json:"other_bytes"`
	Other      string           `json:"other"`
}

// ProjectStorage is a project's part of the database on disk, as the
// cleanup by size measures it (store.ProjectUsage.OnDisk).
type ProjectStorage struct {
	ID    int
	Name  string
	Bytes int64
	Size  string
	// LastReceived is when its newest issue or log came; nil when none is stored.
	LastReceived *time.Time
	// LimitBytes is its disk share of the size limit; 0 at 100% or without a limit.
	LimitBytes int64
	// Oldest is what it still keeps, by the kinds the cleanup deletes.
	Oldest store.OldestKept
	// Dropped is what ingest dropped of it in the last 24 hours, largest first.
	Dropped []store.Dropped
}

// Storage is the data the whole database holds and its limit, which the
// cleanup acts on, with the parts of the projects within access, of only
// those given (nil: all; empty: none).
func (service *Projects) Storage(ctx context.Context, access store.Access, only []int) (Storage, error) {
	usage, err := service.store.ProjectUsage(ctx, only)

	if err != nil {
		return Storage{}, err
	}

	used := usage.Live
	storage := Storage{
		UsedBytes: used, Used: config.FormatSize(used), FilesBytes: usage.Files, Files: config.FormatSize(usage.Files),
		CleanupStartPercent: config.CleanupStartPercent, CleanupStopPercent: config.CleanupStopPercent,
	}

	if limit := service.retention.MaxDatabaseBytes; limit > 0 {
		storage.LimitBytes, storage.Limit = limit, config.FormatSize(limit)
		storage.Percent = int(min(100, used*100/limit))
	}

	storage.OtherBytes = used

	for _, project := range service.Visible(access) {
		if only != nil && !slices.Contains(only, project.ID) {
			continue
		}

		part := ProjectStorage{ID: project.ID, Name: project.Name, Oldest: usage.Oldest[project.ID]}

		part.LimitBytes = store.ShareLimit(storage.LimitBytes, project.DiskShare)

		if service.dropped != nil {
			part.Dropped = service.dropped.Dropped(project.ID)
		}

		if last, ok := usage.LastReceived[project.ID]; ok {
			part.LastReceived = &last
		}

		part.Bytes = min(storage.OtherBytes, usage.OnDisk[project.ID])
		part.Size = config.FormatSize(part.Bytes)
		storage.OtherBytes -= part.Bytes

		storage.Projects = append(storage.Projects, part)
	}

	storage.Other = config.FormatSize(storage.OtherBytes)

	return storage, nil
}

// Contact is whether an app reaches a project.
type Contact struct {
	// Connected: it sent a request with its key, of any kind (SDKs send a
	// session at start), or has stored something since its key was last reset.
	Connected bool
	// ConnectedAt is its first request; nil before, or when only data stored
	// before first requests were recorded tells it is connected.
	ConnectedAt *time.Time
	// Received: it has stored an error or a log.
	Received bool
}

// Contact tells whether an app reaches the project, for its setup page
// (Check's refusals).
func (service *Projects) Contact(ctx context.Context, access store.Access, projectID int) (Contact, error) {
	if err := service.Check(access, projectID); err != nil {
		return Contact{}, err
	}

	stored, err := service.Get(ctx, access, projectID)

	if err != nil {
		return Contact{}, err
	}

	usage, err := service.store.ProjectUsage(ctx, []int{projectID})
	receivedAt, received := usage.LastReceived[projectID]
	// Data stored before a DSN reset tells nothing of the new key.
	contact := Contact{Received: received, Connected: received && (stored.KeyChangedAt == nil || receivedAt.After(*stored.KeyChangedAt))}

	if at, ok := usage.FirstContact[projectID]; ok {
		contact.Connected, contact.ConnectedAt = true, &at
	}

	return contact, err
}

// Cleanups are the runs of the cleanup by size the store keeps, newest
// first, as access shows them (VisibleRun).
func (service *Projects) Cleanups(ctx context.Context, access store.Access) ([]ShownRun, error) {
	runs, err := service.store.CleanupHistory(ctx, store.CleanupRunsKept)
	shown := []ShownRun{}

	for _, run := range runs {
		if run, ok := VisibleRun(access, run); ok {
			shown = append(shown, run)
		}
	}

	return shown, err
}

// ShownRun is a cleanup run as access shows it. Its sizes are the
// database's, so Left (store.CleanupRun.Left) is read from every step,
// those left out included.
type ShownRun struct {
	Run  store.CleanupRun
	Left int64
}

// VisibleRun is a run as access shows it, in the Cleanup history and in the
// notice a connection gets: none of a project outside it; a run over the
// database with the counts of the projects within it by name and the others'
// as one store.OtherProjects, as the Projects page shows the rest of the
// database; its sizes are the database's.
func VisibleRun(access store.Access, run store.CleanupRun) (ShownRun, bool) {
	shown := ShownRun{Run: run, Left: run.Left()}

	if access.All() {
		return shown, true
	}

	if run.Project != 0 && !access.Sees(run.Project) {
		return shown, false
	}

	steps := make([]store.CleanupStep, 0, len(run.Steps))

	for _, step := range run.Steps {
		projects := make(map[int]*store.CleanupCounts, len(step.Projects))

		for id, counts := range step.Projects {
			if access.Sees(id) {
				projects[id] = counts

				continue
			}

			other := projects[store.OtherProjects]

			if other == nil {
				other = &store.CleanupCounts{}
				projects[store.OtherProjects] = other
			}

			other.Add(*counts)
		}

		step.Projects = projects
		steps = append(steps, step)
	}

	shown.Run.Steps = steps

	return shown, true
}
