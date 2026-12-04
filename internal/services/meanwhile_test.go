package services

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/oauth"
	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/database"
	"github.com/devforth/exceptic/internal/storage/store"
)

// changedMeanwhile is a store where an admin changes the target just before
// each write that acts on them: after the services' check, before the batch.
type changedMeanwhile struct {
	*database.Store

	target string
	change store.UserChange
}

func (meanwhile changedMeanwhile) apply(ctx context.Context, id string) {
	if id == meanwhile.target {
		_ = meanwhile.Store.UpdateUser(ctx, id, meanwhile.change)
	}
}

func (meanwhile changedMeanwhile) UpdateUser(ctx context.Context, id string, change store.UserChange) error {
	meanwhile.apply(ctx, id)

	return meanwhile.Store.UpdateUser(ctx, id, change)
}

func (meanwhile changedMeanwhile) SetPassword(ctx context.Context, id string, change store.PasswordChange) error {
	meanwhile.apply(ctx, id)

	return meanwhile.Store.SetPassword(ctx, id, change)
}

func (meanwhile changedMeanwhile) DeleteUser(ctx context.Context, id string, by store.User) error {
	meanwhile.apply(ctx, id)

	return meanwhile.Store.DeleteUser(ctx, id, by)
}

func (meanwhile changedMeanwhile) EndUserSession(ctx context.Context, id, sessionID string, by store.User) error {
	meanwhile.apply(ctx, id)

	return meanwhile.Store.EndUserSession(ctx, id, sessionID, by)
}

func (meanwhile changedMeanwhile) UnlinkGoogle(ctx context.Context, id, keep string, by store.User) error {
	meanwhile.apply(ctx, id)

	return meanwhile.Store.UnlinkGoogle(ctx, id, keep, by)
}

func (meanwhile changedMeanwhile) DeleteGrant(ctx context.Context, id string, by store.User) error {
	meanwhile.apply(ctx, meanwhile.target)

	return meanwhile.Store.DeleteGrant(ctx, id, by)
}

// storedUser stores a user who acts in a test; the store's batch reads them as stored.
func storedUser(t *testing.T, stored *database.Store, email, role string, projects ...int) store.User {
	t.Helper()

	user := store.User{Email: email, Role: role}

	if projects != nil {
		user.Access = store.OnlyProjects(projects...)
	}

	id, err := stored.CreateUser(context.Background(), user, "x")

	if err != nil {
		t.Fatal(err)
	}

	user.ID = id

	return user
}

// A change of a user refused in the store's batch, because an admin changed
// the user after the services' check, gets the refusal a new request would.
func TestRefusalOfAUserChangedMeanwhile(t *testing.T) {
	ctx := context.Background()
	meanwhile := map[string]struct {
		change store.UserChange
		want   error
	}{
		"made an admin":   {store.UserChange{Name: "target", Role: store.RoleAdmin}, ErrHidden},
		"given project 2": {store.UserChange{Name: "target", Role: store.RoleUser, Access: new(store.OnlyProjects(1, 2))}, ErrForbidden},
	}

	changes := map[string]func(services *All, viewer store.User, target, grant string) error{
		"reset the password": func(services *All, viewer store.User, target, _ string) error {
			_, err := services.Users.ResetPassword(ctx, viewer, target)

			return err
		},
		"delete": func(services *All, viewer store.User, target, _ string) error {
			return services.Users.Delete(ctx, viewer, target)
		},
		"end the session": func(services *All, viewer store.User, target, _ string) error {
			return services.Users.EndSession(ctx, viewer, target, "session", "")
		},
		"unlink Google": func(services *All, viewer store.User, target, _ string) error {
			return services.Users.UnlinkGoogle(ctx, viewer, target, "")
		},
		"rename": func(services *All, viewer store.User, target, _ string) error {
			_, err := services.Users.Update(ctx, viewer, target, UserInput{Name: "renamed", Role: store.RoleUser})

			return err
		},
		"disconnect the agent": func(services *All, viewer store.User, _, grant string) error {
			_, _, err := services.Agents.Disconnect(ctx, viewer, grant)

			return err
		},
	}

	for changed, test := range meanwhile {
		for name, act := range changes {
			t.Run(changed+"/"+name, func(t *testing.T) {
				stored := openStore(t)
				operator, viewer := storedUser(t, stored, "operator", store.RoleAdmin), storedUser(t, stored, "viewer", store.RoleUser, 1)
				target, err := stored.CreateUser(ctx, store.User{Email: "target", Name: "target", Role: store.RoleUser, Access: store.OnlyProjects(1)}, "x")

				if err != nil {
					t.Fatal(err)
				}

				if err := stored.ReplacePersonalToken(ctx, target, "token", time.Now()); err != nil {
					t.Fatal(err)
				}

				grants, err := stored.ListGrants(ctx, target, time.Now())

				if err != nil || len(grants) != 1 {
					t.Fatalf("grants %+v, %v", grants, err)
				}

				change := test.change
				change.By = operator
				database := changedMeanwhile{Store: stored, target: target, change: change}
				services := &All{
					Users:  &Users{logger: slog.New(slog.DiscardHandler), store: database, now: time.Now},
					Agents: newAgents(&oauth.Server{Store: database}, database, &config.Config{}),
				}

				if err := act(services, viewer, target, grants[0].ID); !errors.Is(err, test.want) {
					t.Errorf("refusal %v, want %v", err, test.want)
				}

				if _, err := stored.GetUser(ctx, target); err != nil {
					t.Errorf("the user: %v", err)
				}
			})
		}
	}
}
