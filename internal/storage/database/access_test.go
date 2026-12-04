package database

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/storage/kv"
	"github.com/devforth/exceptic/internal/storage/store"
)

func sameAccess(got, want store.Access) bool {
	return got.Limited == want.Limited && slices.Equal(got.ProjectIDs, want.ProjectIDs)
}

// A user stored before access existed sees every project.
func TestUserWithoutAccessSeesAll(t *testing.T) {
	var user userRecord

	if err := json.Unmarshal([]byte(`{"ID":"abcd1234","Username":"dev","Role":"user","password_hash":"x"}`), &user); err != nil {
		t.Fatal(err)
	}

	if !user.ProjectAccess().All() {
		t.Errorf("access: %+v", user.Access)
	}
}

func (database *Store) testUser(t *testing.T, name string, access store.Access) string {
	t.Helper()

	id, err := database.CreateUser(context.Background(), store.User{Email: name, Role: store.RoleUser, Access: access}, "x")

	if err != nil {
		t.Fatal(err)
	}

	return id
}

func (database *Store) accessOf(t *testing.T, id string) store.Access {
	t.Helper()

	user, err := database.GetUser(context.Background(), id)

	if err != nil {
		t.Fatal(err)
	}

	return user.Access
}

// A limited owner gets a new project in the same batch; a deleted project
// leaves every user's access, and an emptied one stays limited.
func TestProjectAccessFollowsProjects(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	limited := database.testUser(t, "limited", store.OnlyProjects(5))
	everyone := database.testUser(t, "everyone", store.Access{})

	id, err := database.CreateProject(ctx, store.Project{Name: "worker", PublicKey: "0123456789abcdef"}, time.Now(), limited)

	if err != nil {
		t.Fatal(err)
	}

	if access := database.accessOf(t, limited); !sameAccess(access, store.OnlyProjects(5, id)) {
		t.Errorf("the limited owner: %+v", access)
	}

	if _, err := database.CreateProject(ctx, store.Project{Name: "api", PublicKey: "fedcba9876543210"}, time.Now(), everyone); err != nil {
		t.Fatal(err)
	}

	if access := database.accessOf(t, everyone); !access.All() {
		t.Errorf("an owner with every project: %+v", access)
	}

	only := database.testUser(t, "only", store.OnlyProjects(id))

	if err := database.DeleteProject(ctx, id); err != nil {
		t.Fatal(err)
	}

	if access := database.accessOf(t, limited); !sameAccess(access, store.OnlyProjects(5)) {
		t.Errorf("after the delete: %+v", access)
	}

	if access := database.accessOf(t, only); !access.Limited || len(access.ProjectIDs) != 0 {
		t.Errorf("a user with only the deleted project: %+v", access)
	}
}

// actor stores user under its own ID and email, as the batch of a change reads its actor.
func (database *Store) actor(t *testing.T, user store.User) store.User {
	t.Helper()

	user.Email = user.ID

	if err := database.db.Update(true, func(batch *kv.Batch) error {
		return database.users.Save(batch, userRecord{User: user, PasswordHash: "x"})
	}); err != nil {
		t.Fatal(err)
	}

	return user
}

// operator is a stored admin apart from the users a test changes.
func (database *Store) operator(t *testing.T) store.User {
	return database.actor(t, store.User{ID: "operator", Role: store.RoleAdmin})
}

// viewer is a stored user of the role user with these projects.
func (database *Store) viewer(t *testing.T, id string, projects ...int) store.User {
	return database.actor(t, store.User{ID: id, Role: store.RoleUser, Access: store.OnlyProjects(projects...)})
}

// Two limited users saving one user at once keep each other's part.
func TestUpdateUserMergesAccess(t *testing.T) {
	ctx := context.Background()
	database := openTest(t)
	target := database.testUser(t, "target", store.OnlyProjects(1, 2, 3))

	var wait sync.WaitGroup

	for _, by := range []store.User{database.viewer(t, "viewer14", 1, 4), database.viewer(t, "viewer25", 2, 5)} {
		wait.Go(func() {
			change := store.UserChange{Name: "target", Role: store.RoleUser, By: by, Access: new(by.Access)}

			if err := database.UpdateUser(ctx, target, change); err != nil {
				t.Error(err)
			}
		})
	}

	wait.Wait()

	if access := database.accessOf(t, target); !sameAccess(access, store.OnlyProjects(1, 2, 3, 4, 5)) {
		t.Errorf("access: %+v", access)
	}

	locked := store.UserChange{Name: "target", Role: store.RoleUser, By: database.viewer(t, "viewer", 1), Access: &store.Access{}}

	if err := database.UpdateUser(ctx, target, locked); !errors.Is(err, store.ErrAccessLocked) {
		t.Errorf("a limited user gave every project: %v", err)
	}

	// Name and role change only by someone who has all the user's projects.
	for _, change := range []store.UserChange{
		{Name: "target", Role: store.RoleAdmin},
		{Name: "renamed", Role: store.RoleUser},
	} {
		change.By = database.viewer(t, "viewer", 1, 2)

		if err := database.UpdateUser(ctx, target, change); !errors.Is(err, store.ErrTakeOverLocked) {
			t.Errorf("%+v by a user without project 3: %v", change, err)
		}
	}

	if err := database.UpdateUser(ctx, target, store.UserChange{Name: "renamed", Role: store.RoleAdmin, By: database.viewer(t, "viewer", 1, 2, 3, 4, 5)}); err != nil {
		t.Errorf("a role change by a user with all of them: %v", err)
	}
}

// changeOfAUser is a change of the user target made by by.
type changeOfAUser func(t *testing.T, database *Store, target string, by store.User) error

// changesOfAUser are every write that acts on another user.
func changesOfAUser(now time.Time) map[string]changeOfAUser {
	ctx := context.Background()

	return map[string]changeOfAUser{
		"reset the password": func(_ *testing.T, database *Store, target string, by store.User) error {
			return database.SetPassword(ctx, target, store.PasswordChange{Hash: "new", MustChangePassword: true, RevokeAgents: true, By: &by})
		},
		"delete": func(_ *testing.T, database *Store, target string, by store.User) error {
			return database.DeleteUser(ctx, target, by)
		},
		"end the session": func(_ *testing.T, database *Store, target string, by store.User) error {
			return database.EndUserSession(ctx, target, store.SessionID("session"), by)
		},
		"unlink Google": func(_ *testing.T, database *Store, target string, by store.User) error {
			return database.UnlinkGoogle(ctx, target, "", by)
		},
		"disconnect the agent": func(t *testing.T, database *Store, target string, by store.User) error {
			grants, err := database.ListGrants(ctx, target, now)

			if err != nil || len(grants) != 1 {
				t.Fatalf("grants %+v, %v", grants, err)
			}

			return database.DeleteGrant(ctx, grants[0].ID, by)
		},
		"rename": func(t *testing.T, database *Store, target string, by store.User) error {
			user, err := database.GetUser(ctx, target)

			if err != nil {
				t.Fatal(err)
			}

			return database.UpdateUser(ctx, target, store.UserChange{Name: "renamed", Role: user.Role, By: by})
		},
		"change the access": func(t *testing.T, database *Store, target string, by store.User) error {
			user, err := database.GetUser(ctx, target)

			if err != nil {
				t.Fatal(err)
			}

			// Only the access: the name and role as stored.
			return database.UpdateUser(ctx, target, store.UserChange{Name: user.DisplayName(), Role: user.Role, By: by, Access: new(store.OnlyProjects())})
		},
	}
}

// signedInTarget stores a user with a Google session, a personal token and a linked Google account.
func (database *Store) signedInTarget(t *testing.T, role string, access store.Access, now time.Time) string {
	t.Helper()

	ctx := context.Background()
	target, err := database.CreateUser(ctx, store.User{Email: "target", Role: role, Access: access}, "x")

	if err != nil {
		t.Fatal(err)
	}

	if err := database.CreateSession(ctx, store.NewSession{TokenHash: "session", UserID: target, Method: store.SignInGoogle, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	if err := database.ReplacePersonalToken(ctx, target, "token", now); err != nil {
		t.Fatal(err)
	}

	if err := database.LinkGoogle(ctx, target, "target", "google-1", now); err != nil {
		t.Fatal(err)
	}

	return target
}

// refusedUnchanged runs act and expects ErrTakeOverLocked with the target as it was.
func (database *Store) refusedUnchanged(t *testing.T, target string, now time.Time, act func() error) {
	t.Helper()

	before, err := database.user(database.db, target)

	if err != nil {
		t.Fatal(err)
	}

	if err := act(); !errors.Is(err, store.ErrTakeOverLocked) {
		t.Fatalf("refusal %v, want ErrTakeOverLocked", err)
	}

	after, err := database.user(database.db, target)

	if err != nil {
		t.Fatalf("the user is gone: %v", err)
	}

	if after.PasswordHash != before.PasswordHash || after.Name != before.Name || after.GoogleSub == "" || !sameAccess(after.Access, before.Access) {
		t.Errorf("the user changed: %+v, was %+v", after, before)
	}

	if _, err := database.SessionUser(context.Background(), "session", now); err != nil {
		t.Errorf("the session ended: %v", err)
	}

	if has, _ := database.HasPersonalToken(context.Background(), target); !has {
		t.Error("the agent was disconnected")
	}
}

// Every change of another user decides who may make it in its own batch,
// against the user as stored: one an admin changed after the viewer's check
// (now an admin, or with a project the viewer lacks, or sharing none) is
// refused and stays as it was.
func TestChangesOfAUserAreCheckedInTheirBatch(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

	meanwhile := map[string]store.UserChange{
		"made an admin":      {Name: "target", Role: store.RoleAdmin},
		"given project 2":    {Name: "target", Role: store.RoleUser, Access: new(store.OnlyProjects(1, 2))},
		"moved to project 2": {Name: "target", Role: store.RoleUser, Access: new(store.OnlyProjects(2))},
	}

	for changed, change := range meanwhile {
		for name, act := range changesOfAUser(now) {
			// Within the viewer's part, their access change still applies (Access.Replace).
			if changed == "given project 2" && name == "change the access" {
				continue
			}

			t.Run(changed+"/"+name, func(t *testing.T) {
				database := openTest(t)
				viewer := database.viewer(t, "viewer", 1)
				target := database.signedInTarget(t, store.RoleUser, store.OnlyProjects(1), now)

				change.By = database.operator(t)

				if err := database.UpdateUser(ctx, target, change); err != nil {
					t.Fatal(err)
				}

				database.refusedUnchanged(t, target, now, func() error { return act(t, database, target, viewer) })
			})
		}
	}

	// Before the change meanwhile the same viewer may do it, and themselves too.
	database := openTest(t)
	viewer := database.viewer(t, "viewer", 1)
	target := database.testUser(t, "target", store.OnlyProjects(1))

	if err := database.SetPassword(ctx, target, store.PasswordChange{Hash: "new", By: &viewer}); err != nil {
		t.Errorf("a reset by a user with all of the user's projects: %v", err)
	}

	if err := database.UnlinkGoogle(ctx, target, "", store.User{ID: target}); err != nil {
		t.Errorf("unlinking one's own Google account: %v", err)
	}

	if err := database.DeleteUser(ctx, target, viewer); err != nil {
		t.Errorf("a delete by a user with all of the user's projects: %v", err)
	}
}

// The batch reads the viewer as stored too: one an admin demoted, narrowed
// or deleted after the services' check is refused and changes nothing.
func TestViewerIsReadInTheBatch(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

	meanwhile := map[string]struct {
		viewer, target store.User
		change         func(database *Store, viewer string, operator store.User) error
	}{
		"demoted": {
			viewer: store.User{ID: "viewer", Role: store.RoleAdmin},
			target: store.User{Role: store.RoleAdmin},
			change: func(database *Store, viewer string, operator store.User) error {
				return database.UpdateUser(ctx, viewer, store.UserChange{Name: "viewer", Role: store.RoleUser, By: operator})
			},
		},
		"narrowed": {
			viewer: store.User{ID: "viewer", Role: store.RoleUser, Access: store.OnlyProjects(1)},
			target: store.User{Role: store.RoleUser, Access: store.OnlyProjects(1)},
			change: func(database *Store, viewer string, operator store.User) error {
				change := store.UserChange{Name: "viewer", Role: store.RoleUser, By: operator, Access: new(store.OnlyProjects(2))}

				return database.UpdateUser(ctx, viewer, change)
			},
		},
		"deleted": {
			viewer: store.User{ID: "viewer", Role: store.RoleUser, Access: store.OnlyProjects(1)},
			target: store.User{Role: store.RoleUser, Access: store.OnlyProjects(1)},
			change: func(database *Store, viewer string, operator store.User) error {
				return database.DeleteUser(ctx, viewer, operator)
			},
		},
	}

	for changed, test := range meanwhile {
		for name, act := range changesOfAUser(now) {
			t.Run(changed+"/"+name, func(t *testing.T) {
				database := openTest(t)
				viewer := database.actor(t, test.viewer)
				target := database.signedInTarget(t, test.target.Role, test.target.Access, now)

				if err := test.change(database, viewer.ID, database.operator(t)); err != nil {
					t.Fatal(err)
				}

				database.refusedUnchanged(t, target, now, func() error { return act(t, database, target, viewer) })
			})
		}
	}
}

// The delivery log within some connections and projects; a message stored
// before messages had projects only with every project.
func TestOutboxChannels(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	database := openTest(t)

	for channel, projectIDs := range map[string][]int{"first": {1}, "second": {1, 2}, "third": nil} {
		if err := database.EnqueueOutbox(ctx, []string{channel}, projectIDs, "notification", []byte(`{}`), now); err != nil {
			t.Fatal(err)
		}
	}

	for _, test := range []struct {
		filter store.OutboxFilter
		want   int
	}{
		{store.OutboxFilter{}, 3},
		{store.OutboxFilter{Channels: []string{}}, 0},
		{store.OutboxFilter{Channels: []string{"first", "third"}}, 2},
		{store.OutboxFilter{Channels: []string{"first", "third"}, Status: store.OutboxPending}, 2},
		{store.OutboxFilter{Channels: []string{"first", "third"}, Channel: "second"}, 0},
		{store.OutboxFilter{Channels: []string{"first"}, Channel: "first", Status: store.OutboxPending}, 1},
		{store.OutboxFilter{Access: store.OnlyProjects(1)}, 1},
		{store.OutboxFilter{Access: store.OnlyProjects(1, 2)}, 2},
		{store.OutboxFilter{Access: store.OnlyProjects(1, 2), Channel: "third"}, 0},
	} {
		count, err := database.CountOutbox(ctx, test.filter)
		records, listErr := database.ListOutbox(ctx, test.filter)

		if err != nil || listErr != nil || count != test.want || len(records) != test.want {
			t.Errorf("%+v: count %d, list %d, want %d (%v, %v)", test.filter, count, len(records), test.want, err, listErr)
		}
	}
}
