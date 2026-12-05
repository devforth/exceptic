package database

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/kv"
	"github.com/devforth/exceptic/internal/storage/store"
)

// purgeDeleted runs the purge job as it runs once the deleted projects' keep is over.
func purgeDeleted(ctx context.Context, database *Store) error {
	now := database.now
	database.SetClock(func() time.Time { return now().Add(config.DeletedProjectKeep) })

	defer database.SetClock(now)

	return database.PurgeProjects(ctx)
}

// seedDeletable stores projects 1 "backend" and 2 "frontend", each with
// three issues and ten logs.
func seedDeletable(t *testing.T, database *Store) {
	t.Helper()

	ctx := context.Background()

	for _, project := range []store.Project{{ID: 1, Name: "backend", PublicKey: "0123456789abcdef"}, {ID: 2, Name: "frontend", PublicKey: "abcdef0123456789"}} {
		if err := database.AddProjects(ctx, database.now(), project); err != nil {
			t.Fatal(err)
		}

		for index := range 3 {
			if _, err := database.SaveEvent(ctx, store.NewEvent{ProjectID: project.ID, EventID: project.Name + string(rune('a'+index)), Fingerprint: string(rune('a' + index)),
				Title: "Error", Level: "error", Timestamp: database.now(), ReceivedAt: database.now(), Payload: []byte(`{}`)}); err != nil {
				t.Fatal(err)
			}
		}
	}

	writeLogs(t, database, "info", 20, "line")
}

func projectIssues(t *testing.T, database *Store, project int) int {
	t.Helper()

	issues, _, err := database.CountIssues(context.Background(), store.IssueFilter{ProjectIDs: []int{project}})

	if err != nil {
		t.Fatal(err)
	}

	return issues
}

// A delete keeps the data and frees the name; the purge comes after
// config.DeletedProjectKeep and takes the data, the record and the rest.
func TestDeleteKeepsDataUntilThePurge(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	deletedAt := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	clockAt(database, deletedAt)
	seedDeletable(t, database)

	if _, err := database.MarkContact(1, "0123456789abcdef", deletedAt); err != nil {
		t.Fatal(err)
	}

	if err := database.AddDropped(ctx, []store.DroppedTotal{{ProjectID: 1, Logs: 1, Since: deletedAt, Last: deletedAt}}); err != nil {
		t.Fatal(err)
	}

	var purged []int

	database.OnProjectPurged(func(id int) { purged = append(purged, id) })

	groups := database.db.Groups()

	if err := database.DeleteProject(ctx, 1); err != nil {
		t.Fatal(err)
	}

	if err := database.DeleteProject(ctx, 1); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deleting it again: %v", err)
	}

	if project, err := database.GetProject(ctx, 1); err != nil || project.DeletedAt == nil || !project.DeletedAt.Equal(deletedAt) {
		t.Fatalf("deleted project: %+v, %v", project, err)
	}

	if issues, logs := projectIssues(t, database, 1), projectLogs(t, database, 1); issues != 3 || logs != 10 {
		t.Fatalf("the delete left %d issues and %d logs, want 3 and 10", issues, logs)
	}

	if !maps.Equal(groups, database.db.Groups()) {
		t.Errorf("project byte counters %v, before the delete %v", database.db.Groups(), groups)
	}

	// Its name is free; its key stays its own, for a restore.
	if _, err := database.CreateProject(ctx, store.Project{Name: "backend", PublicKey: "fedcba9876543210"}, deletedAt, ""); err != nil {
		t.Fatalf("a new project with the deleted one's name: %v", err)
	}

	if _, err := database.CreateProject(ctx, store.Project{Name: "api", PublicKey: "0123456789abcdef"}, deletedAt, ""); !errors.Is(err, store.ErrProjectConflict) {
		t.Errorf("a new project with the deleted one's key: %v", err)
	}

	for name, change := range map[string]error{
		"update":     database.UpdateProject(ctx, store.Project{ID: 1, Name: "renamed"}),
		"pause":      database.SetProjectPaused(ctx, 1, true),
		"rotate key": database.RotateProjectKey(ctx, 1, "aaaaaaaaaaaaaaaa", deletedAt),
	} {
		if !errors.Is(change, store.ErrNotFound) {
			t.Errorf("%s of a deleted project: %v", name, change)
		}
	}

	clockAt(database, deletedAt.Add(config.DeletedProjectKeep-time.Minute))

	if err := database.PurgeProjects(ctx); err != nil {
		t.Fatal(err)
	}

	if issues := projectIssues(t, database, 1); issues != 3 || len(purged) != 0 {
		t.Fatalf("a purge before the keep is over left %d of 3 issues, purged %v", issues, purged)
	}

	clockAt(database, deletedAt.Add(config.DeletedProjectKeep))

	if err := database.PurgeProjects(ctx); err != nil {
		t.Fatal(err)
	}

	if issues, logs := projectIssues(t, database, 1), projectLogs(t, database, 1); issues != 0 || logs != 0 {
		t.Fatalf("the purge left %d issues and %d logs", issues, logs)
	}

	if issues, logs := projectIssues(t, database, 2), projectLogs(t, database, 2); issues != 3 || logs != 10 {
		t.Fatalf("the purge took project 2's data: %d issues, %d logs left", issues, logs)
	}

	if _, err := database.GetProject(ctx, 1); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the purged project's record: %v", err)
	}

	if _, ok := database.FirstContact(1); ok {
		t.Error("the purged project's first contact kept")
	}

	if totals, _ := database.DroppedTotals(ctx); len(totals) != 0 {
		t.Errorf("the purged project's dropped totals kept: %v", totals)
	}

	if !slices.Equal(purged, []int{1}) {
		t.Errorf("told of purges %v, want [1]", purged)
	}
}

// A marker stored before deleted projects were kept has no record: Verify
// accepts it and the first purge takes the data at once.
func TestOldPurgeMarkerPurgesAtOnce(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	seedDeletable(t, database)

	err := database.db.Update(true, func(batch *kv.Batch) error {
		project, err := database.projects.Get(batch, projectKey(1))

		if err != nil {
			return err
		}

		if err := database.projects.Delete(batch, project); err != nil {
			return err
		}

		return database.purges.Save(batch, projectPurge{ProjectID: 1})
	})

	if err != nil {
		t.Fatal(err)
	}

	if problems, err := database.Verify(); err != nil || len(problems) != 0 {
		t.Fatalf("an old marker: %v, %v", problems, err)
	}

	if err := database.PurgeProjects(ctx); err != nil {
		t.Fatal(err)
	}

	if issues, logs := projectIssues(t, database, 1), projectLogs(t, database, 1); issues != 0 || logs != 0 {
		t.Fatalf("an old marker left %d issues and %d logs", issues, logs)
	}
}

// A purge started (by the size check) is finished by the next purge whatever
// its time, and a restore is refused from its start.
func TestStartedPurgeIsFinished(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	seedDeletable(t, database)

	if err := database.DeleteProject(ctx, 1); err != nil {
		t.Fatal(err)
	}

	stopped, cancel := context.WithCancel(ctx)
	cancel()

	if _, err := database.purgeProject(stopped, 1, true); !errors.Is(err, context.Canceled) {
		t.Fatalf("a stopped purge: %v", err)
	}

	if issues := projectIssues(t, database, 1); issues != 3 {
		t.Fatalf("a stopped purge deleted %d of 3 issues", 3-issues)
	}

	if err := database.RestoreProject(ctx, 1, ""); !errors.Is(err, store.ErrPurgeStarted) {
		t.Fatalf("a restore once the purge started: %v", err)
	}

	if started, err := database.PurgesStarted(ctx); err != nil || !started[1] {
		t.Fatalf("purges started: %v, %v", started, err)
	}

	if err := database.PurgeProjects(ctx); err != nil {
		t.Fatal(err)
	}

	if issues := projectIssues(t, database, 1); issues != 0 {
		t.Fatalf("the purge started was not finished: %d issues left", issues)
	}
}

// A restore makes the project live again and gives it back to the users and
// connections its delete took it from, those still there; a taken name asks for another.
func TestRestoreProject(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	seedDeletable(t, database)

	both := database.testUser(t, "both", store.OnlyProjects(1, 2))
	only := database.testUser(t, "only", store.OnlyProjects(1))
	promoted := database.testUser(t, "promoted", store.OnlyProjects(1))
	removed := database.testUser(t, "removed", store.OnlyProjects(1))
	connection := func(name string, projects []int, active bool) string {
		// Each its own destination: deleting a chat's connection deletes its destination.
		destination, _ := database.CreateDestination(ctx, store.Destination{Type: "slack", Verified: true}, time.Now())
		id, err := database.CreateConnection(ctx, store.Connection{Name: name, DestinationID: destination, ProjectIDs: projects, Active: active}, time.Now())

		if err != nil {
			t.Fatal(err)
		}

		return id
	}
	shared, alone, paused, gone := connection("Shared", []int{1, 2}, true), connection("Alone", []int{1}, true), connection("Paused", []int{1}, false), connection("Gone", []int{1}, true)

	if err := database.DeleteProject(ctx, 1); err != nil {
		t.Fatal(err)
	}

	if access := database.accessOf(t, both); !sameAccess(access, store.OnlyProjects(2)) {
		t.Fatalf("after the delete: %+v", access)
	}

	err := database.db.Update(true, func(batch *kv.Batch) error {
		user, err := database.user(batch, promoted)
		user.Role = store.RoleAdmin

		return errors.Join(err, database.users.Save(batch, user))
	})

	if err != nil {
		t.Fatal(err)
	}

	if err := database.DeleteUser(ctx, removed, store.User{ID: promoted, Role: store.RoleAdmin}); err != nil {
		t.Fatal(err)
	}

	if err := database.DeleteConnection(ctx, gone); err != nil {
		t.Fatal(err)
	}

	if _, err := database.CreateProject(ctx, store.Project{Name: "backend", PublicKey: "fedcba9876543210"}, time.Now(), ""); err != nil {
		t.Fatal(err)
	}

	if err := database.RestoreProject(ctx, 1, ""); !errors.Is(err, store.ErrProjectConflict) {
		t.Fatalf("a restore under a taken name: %v", err)
	}

	if err := database.RestoreProject(ctx, 1, "backend-old"); err != nil {
		t.Fatal(err)
	}

	if project, err := database.GetProject(ctx, 1); err != nil || project.DeletedAt != nil || project.Name != "backend-old" {
		t.Fatalf("restored project: %+v, %v", project, err)
	}

	if err := database.RestoreProject(ctx, 1, ""); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("restoring a live project: %v", err)
	}

	for user, want := range map[string]store.Access{both: store.OnlyProjects(2, 1), only: store.OnlyProjects(1), promoted: store.OnlyProjects()} {
		if access := database.accessOf(t, user); !sameAccess(access, want) {
			t.Errorf("user %s after the restore: %+v, want %+v", user, access, want)
		}
	}

	for id, want := range map[string]bool{shared: true, alone: true, paused: false} {
		if saved, err := database.GetConnection(ctx, id); err != nil || !slices.Contains(saved.ProjectIDs, 1) || !slices.IsSorted(saved.ProjectIDs) || saved.Active != want {
			t.Errorf("connection %s after the restore: %v, active %v (want %v), %v", saved.Name, saved.ProjectIDs, saved.Active, want, err)
		}
	}

	// Stored again from the restore on.
	if _, err := database.SaveEvent(ctx, store.NewEvent{ProjectID: 1, EventID: "late", Fingerprint: "late",
		Title: "Error", Level: "error", Timestamp: time.Now(), ReceivedAt: time.Now(), Payload: []byte(`{}`)}); err != nil {
		t.Fatalf("an event after the restore: %v", err)
	}
}

// A user or connection saved with a project the services checked before its delete landed
// does not get it back: the batch that saves them leaves it out.
func TestSaveLeavesOutAProjectDeletedMeanwhile(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	seedDeletable(t, database)

	user := database.testUser(t, "user", store.OnlyProjects(2))
	destination, _ := database.CreateDestination(ctx, store.Destination{Type: "slack", Verified: true}, time.Now())
	connection, err := database.CreateConnection(ctx, store.Connection{Name: "Chat", DestinationID: destination, ProjectIDs: []int{2}, Active: true}, time.Now())

	if err != nil {
		t.Fatal(err)
	}

	if err := database.DeleteProject(ctx, 1); err != nil {
		t.Fatal(err)
	}

	adminID, err := database.CreateUser(ctx, store.User{Email: "admin", Role: store.RoleAdmin}, "x")

	if err != nil {
		t.Fatal(err)
	}

	admin := store.User{ID: adminID, Role: store.RoleAdmin}
	access := store.OnlyProjects(1, 2)

	if err := database.UpdateUser(ctx, user, store.UserChange{Name: "user", Role: store.RoleUser, By: admin, Access: &access}); err != nil {
		t.Fatal(err)
	}

	added, err := database.CreateUser(ctx, store.User{Email: "added", Role: store.RoleUser, Access: access}, "x")

	if err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{user, added} {
		if got := database.accessOf(t, id); !sameAccess(got, store.OnlyProjects(2)) {
			t.Errorf("user %s: %+v", id, got)
		}
	}

	saved, err := database.GetConnection(ctx, connection)

	if err != nil {
		t.Fatal(err)
	}

	saved.ProjectIDs = []int{1, 2}

	if err := database.UpdateConnection(ctx, saved); err != nil {
		t.Fatal(err)
	}

	created, err := database.CreateConnection(ctx, store.Connection{Name: "New", DestinationID: destination, ProjectIDs: []int{1, 2}}, time.Now())

	if err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{connection, created} {
		if got, err := database.GetConnection(ctx, id); err != nil || !slices.Equal(got.ProjectIDs, []int{2}) {
			t.Errorf("connection %s: %v, %v", id, got.ProjectIDs, err)
		}
	}
}
