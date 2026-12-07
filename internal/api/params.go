package api

import (
	"cmp"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/services"
	"github.com/devforth/exceptic/internal/storage/store"
)

// Lists return DefaultLimit rows unless limit says otherwise (0 too),
// MaxLimit at most (the schema of every limit says so, see Define).
const (
	DefaultLimit = 20
	MaxLimit     = 100
)

// Page is a list with the cursor of the next page; no cursor on the last one.
type Page[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"next_cursor,omitempty"`
}

// cursorInput is the cursor of a list input.
type cursorInput struct {
	Cursor string `json:"cursor,omitempty" jsonschema:"next_cursor of the previous page."`
}

// offsetPage is a page of rows read with one extra row past limit at
// offset, which tells whether there is a next one.
func offsetPage[R, T any](rows []R, offset, limit int, view func(R) T) Page[T] {
	output := Page[T]{Items: []T{}}
	rows, more := store.Page(rows, limit)

	for _, row := range rows {
		output.Items = append(output.Items, view(row))
	}

	if more {
		output.NextCursor = strconv.Itoa(offset + limit)
	}

	return output
}

// pageLimit is the page size of a limit the schema has checked.
func pageLimit(limit int) int {
	return cmp.Or(limit, DefaultLimit)
}

var errInvalidCursor = Invalid("invalid cursor: pass next_cursor of the previous page")

// Cursors are plain numbers: an offset for issues and projects (sorted by
// fields that change) and deliveries, the last ID seen for events and logs
// (newest first).
func parseCursor(cursor string) (int64, error) {
	if cursor == "" {
		return 0, nil
	}

	value, err := strconv.ParseInt(cursor, 10, 64)

	if err != nil || value < 0 {
		return 0, errInvalidCursor
	}

	return value, nil
}

// parseOffset reads an offset cursor (issues, projects, deliveries).
func parseOffset(cursor string) (int, error) {
	offset, err := parseCursor(cursor)

	if err != nil {
		return 0, err
	}

	if offset > store.MaxOffset {
		return 0, errInvalidCursor
	}

	return int(offset), nil
}

// projectFinder finds a project by name or ID within access (services.Projects.Find or FindWithData).
type projectFinder func(access store.Access, nameOrID string) (config.Project, error)

// projectIDs resolves projects given by name or ID as a filter (none when
// empty), each once: an unknown one is not found, one outside the call's
// projects forbidden.
func projectIDs(call Call, find projectFinder, namesOrIDs []string) ([]int, error) {
	var ids []int

	for _, nameOrID := range namesOrIDs {
		project, err := find(call.Access(), nameOrID)

		if err != nil {
			return nil, err
		}

		if !slices.Contains(ids, project.ID) {
			ids = append(ids, project.ID)
		}
	}

	return ids, nil
}

// projectsField is projectIDs for a form's field: an unknown project is
// the field's problem (400), one outside the call's projects a refusal
// (403) at the field.
func (handler *handlers) projectsField(call Call, field string, namesOrIDs []string) ([]int, error) {
	ids, err := projectIDs(call, handler.services.Projects.Find, namesOrIDs)

	var reason services.Reason

	if !errors.As(err, &reason) {
		return ids, err
	}

	problem := strings.Replace(reason.Text, "not found: project", "unknown project", 1)
	input := fieldError(0, field, problem)

	if errors.Is(reason, services.ErrHidden) {
		input.status, input.hidden = http.StatusForbidden, true
	}

	return nil, input
}

// rangeFilter reads a data list's projects, deleted ones too, and its since/until times.
func (handler *handlers) rangeFilter(call Call, projects []string, since, until string) (ids []int, from, to time.Time, err error) {
	if ids, err = projectIDs(call, handler.services.Projects.FindWithData, projects); err != nil {
		return nil, from, to, err
	}

	if from, err = parseTime("since", since); err != nil {
		return nil, from, to, err
	}

	to, err = parseTime("until", until)

	return ids, from, to, err
}

func parseTime(name, value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}

	parsed, err := time.Parse(time.RFC3339Nano, value)

	if err != nil {
		return time.Time{}, Invalid("%s must be an RFC 3339 time, e.g. 2026-11-11T10:00:00Z", name)
	}

	return parsed, nil
}
