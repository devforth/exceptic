package services

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/notify"
	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/database"
	"github.com/devforth/exceptic/internal/storage/projects"
	"github.com/devforth/exceptic/internal/storage/store"
)

func TestProjectName(t *testing.T) {
	ctx := context.Background()
	database := openStore(t)

	if err := database.AddProjects(ctx, time.Now(), store.Project{ID: 2, Name: "frontend", PublicKey: "fedcba9876543210fedcba9876543210"}); err != nil {
		t.Fatal(err)
	}

	registry, err := projects.Open(ctx, database)

	if err != nil {
		t.Fatal(err)
	}

	if err := registry.Delete(ctx, 2); err != nil {
		t.Fatal(err)
	}

	service := newProjects(nil, registry, &config.Config{}, nil)

	for id, want := range map[int]string{1: "backend", 2: "frontend (deleted)", 7: "#7", store.OtherProjects: "Other"} {
		if got := service.Name(id); got != want {
			t.Errorf("Name(%d) = %q, want %q", id, got, want)
		}
	}

	// The data filters find a deleted project by ID, name or label, within access only.
	for _, nameOrID := range []string{"2", "frontend", "frontend (deleted)"} {
		if project, err := service.FindWithData(store.Access{}, nameOrID); err != nil || project.ID != 2 {
			t.Errorf("FindWithData(%q) = %+v, %v", nameOrID, project, err)
		}

		if _, err := service.Find(store.Access{}, nameOrID); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("Find(%q) of a deleted project: %v", nameOrID, err)
		}
	}

	if _, err := service.FindWithData(store.OnlyProjects(1), "2"); !errors.Is(err, ErrHidden) {
		t.Errorf("FindWithData outside access: %v", err)
	}
}

// startedStore is a store where every deleted project's purge has started.
type startedStore struct{ *database.Store }

func (startedStore) PurgesStarted(context.Context) (map[int]bool, error) {
	return map[int]bool{2: true}, nil
}

func (startedStore) RestoreProject(context.Context, int, string) error { return store.ErrPurgeStarted }

// A project whose purge has started is no longer listed as restorable, and a
// restore of it says why instead of "not found".
func TestStartedPurgeIsNotRestorable(t *testing.T) {
	ctx := context.Background()
	stored := openStore(t)

	if err := stored.AddProjects(ctx, time.Now(), store.Project{ID: 2, Name: "frontend", PublicKey: "fedcba9876543210fedcba9876543210"}); err != nil {
		t.Fatal(err)
	}

	if err := stored.DeleteProject(ctx, 2); err != nil {
		t.Fatal(err)
	}

	started := startedStore{stored}
	registry, err := projects.Open(ctx, started)

	if err != nil {
		t.Fatal(err)
	}

	service := newProjects(started, registry, &config.Config{}, nil)

	if deleted, err := service.Deleted(ctx); err != nil || len(deleted) != 0 {
		t.Fatalf("deleted projects listed: %+v, %v", deleted, err)
	}

	if _, _, err := service.Restore(ctx, 2, ""); !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), "being purged") {
		t.Fatalf("restore once the purge started: %v", err)
	}
}

// An email connection its project's delete turned off and unsubscribed meanwhile stays off
// at the restore; one untouched is turned on again.
func TestRestoreKeepsAnUnsubscribe(t *testing.T) {
	ctx := context.Background()
	database := openStore(t)
	now := time.Now()
	connection := func(address string) store.Connection {
		destination, err := database.CreateDestination(ctx, store.Destination{Type: config.ChannelEmail, Address: address, Verified: true, VerifiedAt: now}, now)

		if err != nil {
			t.Fatal(err)
		}

		id, err := database.CreateConnection(ctx, store.Connection{Name: address, DestinationID: destination, ProjectIDs: []int{1}, Levels: []string{"error"}, Active: true}, now)

		if err != nil {
			t.Fatal(err)
		}

		return store.Connection{ID: id, DestinationID: destination}
	}
	unsubscribed, untouched := connection("ops@example.com"), connection("dev@example.com")

	if err := database.DeleteProject(ctx, 1); err != nil {
		t.Fatal(err)
	}

	connections := newConnections(slog.New(slog.DiscardHandler), database, notify.Factory{}, config.Projects{}, &config.Config{})

	if _, _, err := connections.Unsubscribe(ctx, unsubscribed.DestinationID); err != nil {
		t.Fatal(err)
	}

	if err := database.RestoreProject(ctx, 1, ""); err != nil {
		t.Fatal(err)
	}

	for id, want := range map[string]bool{unsubscribed.ID: false, untouched.ID: true} {
		if saved, err := database.GetConnection(ctx, id); err != nil || saved.Active != want {
			t.Errorf("connection %s after the restore: active %v, want %v (%v)", saved.Name, saved.Active, want, err)
		}
	}
}
