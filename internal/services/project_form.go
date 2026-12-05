package services

import (
	"fmt"
	"slices"
	"strings"

	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/store"
)

// ProjectChange is what a save sets on a project; a nil field keeps the
// stored value, a pointer to an empty list clears it.
type ProjectChange struct {
	Name *string
	// Color: #rrggbb, or empty for the palette color.
	Color          *string
	LogLevels      *[]string
	DiskShare      *int
	AllowedOrigins *[]string
}

// projectNameProblem is the name field's problem of an invalid name.
const projectNameProblem = "Use letters, digits, '-' and '_' (saved in lowercase), starting with a letter or digit, not digits only."

// applyProjectChange applies change to project and checks every value,
// the stored ones it keeps too, returning the problems by input field.
// paletteColor is the color the project has without its own one; empty for
// a new project, which keeps the color chosen.
func applyProjectChange(change ProjectChange, project *store.Project, recording config.Recording, paletteColor string) Problems {
	problems := Problems{}

	project.Name = config.ProjectNameOf(keepOr(change.Name, project.Name))

	if !config.ValidProjectName(project.Name) {
		problems["name"] = projectNameProblem
	}

	// The palette color is stored as "" so the project keeps following the
	// palette; any other color is stored as chosen. An empty one returns to the palette.
	switch color := strings.ToLower(strings.TrimSpace(keepOr(change.Color, project.Color))); {
	case color == "":
		project.Color = ""
	case !config.ValidColor(color):
		problems["color"] = "Choose a color."
	case paletteColor != "" && color == paletteColor:
		project.Color = ""
	default:
		project.Color = color
	}

	// An empty list records nothing; the default is stored as "use the
	// default", so a project follows RECORD_LOG_LEVELS until it differs.
	project.LogLevels = chosenLevels(keepOr(change.LogLevels, recording.RecordedLogLevels(project.LogLevels)), config.LogLevels, recording.LogLevels)

	if share := keepOr(change.DiskShare, project.Share()); share < store.MinDiskShare || share > store.MaxDiskShare || share%store.DiskShareStep != 0 {
		problems["disk_share"] = fmt.Sprintf("Choose %d%% to %d%% in steps of %d%%.", store.MinDiskShare, store.MaxDiskShare, store.DiskShareStep)
	} else {
		project.DiskShare = share
	}

	if origins, problem := allowedOrigins(keepOr(change.AllowedOrigins, project.AllowedOrigins)); problem != "" {
		problems["allowed_origins"] = problem
	} else {
		project.AllowedOrigins = origins
	}

	return problems
}

// keepOr is the value given, or stored when none is.
func keepOr[T any](given *T, stored T) T {
	if given != nil {
		return *given
	}

	return stored
}

// allowedOrigins reads the origins (empty values skipped, the same one
// once) or says what is wrong.
func allowedOrigins(values []string) ([]string, string) {
	origins := []string{}

	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			continue
		}

		origin, err := config.ParseOrigin(value)

		if err != nil {
			return nil, "Not a site address: " + err.Error() + "."
		}

		if !slices.Contains(origins, origin) {
			origins = append(origins, origin)
		}
	}

	if len(origins) > config.MaxAllowedOrigins {
		return nil, fmt.Sprintf("At most %d domains.", config.MaxAllowedOrigins)
	}

	if len(origins) == 0 {
		return nil, ""
	}

	return origins, ""
}

// chosenLevels keeps the known levels chosen; nil when they are the
// defaults (nil defaults: every level).
func chosenLevels(values, known, defaults []string) *[]string {
	levels := config.InLevelOrder(values, known)

	if defaults == nil {
		defaults = known
	}

	if slices.Equal(levels, config.InLevelOrder(defaults, known)) {
		return nil
	}

	return &levels
}
