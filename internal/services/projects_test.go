package services

import (
	"context"
	"testing"

	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/projects"
	"github.com/devforth/exceptic/internal/storage/store"
)

func TestProjectName(t *testing.T) {
	registry, err := projects.Open(context.Background(), openStore(t))

	if err != nil {
		t.Fatal(err)
	}

	service := newProjects(nil, registry, &config.Config{}, nil)

	for id, want := range map[int]string{1: "backend", 7: "#7", store.OtherProjects: "Other"} {
		if got := service.Name(id); got != want {
			t.Errorf("Name(%d) = %q, want %q", id, got, want)
		}
	}
}
