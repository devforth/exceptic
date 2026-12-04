package services

import (
	"slices"
	"testing"

	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/store"
)

func TestProjectFormLevels(t *testing.T) {
	recording := config.Recording{LogLevels: []string{"warn", "error", "fatal"}}

	var project store.Project

	problems := applyProjectChange(ProjectChange{Name: new("api"), LogLevels: &[]string{"fatal", "warn", "error"}}, &project, recording, "#2563eb")

	if len(problems) > 0 {
		t.Fatalf("problems = %v", problems)
	}

	if project.LogLevels != nil {
		t.Errorf("the default stored as %v, want nil (follow the default)", project.LogLevels)
	}

	// Levels the list does not know are dropped.
	applyProjectChange(ProjectChange{LogLevels: &[]string{"info", "bogus"}}, &project, recording, "#2563eb")

	if project.LogLevels == nil || !slices.Equal(*project.LogLevels, []string{"info"}) {
		t.Errorf("log levels = %v, want [info]", project.LogLevels)
	}

	// Levels not given keep the stored ones.
	applyProjectChange(ProjectChange{}, &project, recording, "#2563eb")

	if project.LogLevels == nil || !slices.Equal(*project.LogLevels, []string{"info"}) {
		t.Errorf("log levels = %v, want [info] kept", project.LogLevels)
	}

	// An empty list records nothing.
	applyProjectChange(ProjectChange{LogLevels: &[]string{}}, &project, recording, "#2563eb")

	if project.LogLevels == nil || len(*project.LogLevels) != 0 {
		t.Errorf("log levels = %v, want an empty list (record none)", project.LogLevels)
	}
}

func TestProjectFormValidation(t *testing.T) {
	project := store.Project{Name: "backend", Color: "#123456"}
	problems := applyProjectChange(ProjectChange{Color: new("#2563EB")}, &project, config.Recording{}, "#2563eb")

	if len(problems) > 0 {
		t.Errorf("problems = %v", problems)
	}

	// The palette color is stored as "" so the project keeps following the palette.
	if project.Color != "" {
		t.Errorf("color = %q, want empty for the palette color", project.Color)
	}

	// Digits only would read as a project ID wherever a name or ID is taken.
	for _, name := range []string{"Not Valid", "3", "-web"} {
		if problems := applyProjectChange(ProjectChange{Name: &name}, &project, config.Recording{}, ""); problems["name"] == "" {
			t.Errorf("invalid name %q accepted", name)
		}
	}

	for _, name := range []string{"web", "3d", "1_api", "v2-api"} {
		if problems := applyProjectChange(ProjectChange{Name: &name}, &project, config.Recording{}, ""); problems["name"] != "" {
			t.Errorf("valid name %q refused: %s", name, problems["name"])
		}
	}
}

// The disk share takes 5% to 100% in steps of 5%; a change without it keeps the stored one.
func TestProjectFormDiskShare(t *testing.T) {
	project := store.Project{Name: "backend", DiskShare: 40}

	if problems := applyProjectChange(ProjectChange{}, &project, config.Recording{}, ""); len(problems) > 0 || project.DiskShare != 40 {
		t.Fatalf("without the field: share %d, problems %v", project.DiskShare, problems)
	}

	for _, want := range []int{5, 35, 100} {
		if problems := applyProjectChange(ProjectChange{DiskShare: &want}, &project, config.Recording{}, ""); len(problems) > 0 || project.DiskShare != want {
			t.Errorf("%d: share %d, problems %v", want, project.DiskShare, problems)
		}
	}

	for _, value := range []int{0, 3, 42, 105, -5} {
		if problems := applyProjectChange(ProjectChange{DiskShare: &value}, &project, config.Recording{}, ""); problems["disk_share"] == "" {
			t.Errorf("%d accepted", value)
		}
	}

	if fresh := (store.Project{Name: "backend"}); len(applyProjectChange(ProjectChange{}, &fresh, config.Recording{}, "")) > 0 || fresh.DiskShare != 100 {
		t.Errorf("a new project's share: %d, want 100", fresh.DiskShare)
	}
}
