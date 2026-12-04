package api

import (
	"context"
	"strconv"
	"time"

	"github.com/devforth/exceptic/internal/platform/config"
)

type listProjectsInput struct {
	Limit int `json:"limit,omitempty" jsonschema:"Projects per page."`
	cursorInput
}

// projectView is a project as list_projects and get_project show it.
type projectView struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	// DSN configures a Sentry SDK to report to the project.
	DSN string `json:"dsn,omitempty"`
	// LogLevels are the log levels recorded, highest first; events of every level are.
	LogLevels []string `json:"log_levels"`
	// Paused: nothing its apps send is stored until it is resumed.
	Paused bool `json:"paused,omitempty"`
}

// projectNamesOf names the projects of ids in their order, a deleted one too.
func (handler *handlers) projectNamesOf(ids []int) []string {
	names := make([]string, 0, len(ids))

	for _, id := range ids {
		names = append(names, handler.services.Projects.Name(id))
	}

	return names
}

func (handler *handlers) projectView(call Call, project config.Project) projectView {
	view := projectView{ID: project.ID, Name: project.Name, Paused: project.Paused}
	view.LogLevels = handler.services.Projects.RecordedLogLevels(project)

	if call.Address != nil {
		view.DSN = project.DSN(call.Address)
	}

	return view
}

type projectOutput struct {
	projectView

	UnresolvedIssues int `json:"unresolved_issues"`
	// Dropped: the logs and events ingest did not store since the first of
	// them, until none is dropped for store.DroppedQuiet; missing when none.
	Dropped *droppedTotal `json:"dropped,omitempty"`
}

type droppedTotal struct {
	Logs   int64     `json:"logs"`
	Events int64     `json:"events"`
	Since  time.Time `json:"since"`
	Last   time.Time `json:"last"`
}

func (handler *handlers) listProjects(ctx context.Context, call Call, input listProjectsInput) (Page[projectOutput], error) {
	output := Page[projectOutput]{Items: []projectOutput{}}
	limit := pageLimit(input.Limit)
	offset, err := parseOffset(input.Cursor)

	if err != nil {
		return output, err
	}

	projects := handler.visibleProjects(call)

	if offset >= len(projects) {
		return output, nil
	}

	counts, err := handler.services.Projects.UnresolvedCounts(ctx, call.Access())

	if err != nil {
		return output, err
	}

	dropped, err := handler.services.Projects.DroppedTotals(ctx, call.Access())

	if err != nil {
		return output, err
	}

	end := min(offset+limit, len(projects))

	for _, project := range projects[offset:end] {
		item := projectOutput{projectView: handler.projectView(call, project), UnresolvedIssues: counts[project.ID]}

		if total, ok := dropped[project.ID]; ok {
			item.Dropped = &droppedTotal{Logs: total.Logs, Events: total.Events, Since: total.Since, Last: total.Last}
		}

		output.Items = append(output.Items, item)
	}

	if end < len(projects) {
		output.NextCursor = strconv.Itoa(end)
	}

	return output, nil
}
