package api

import (
	"fmt"
	"maps"

	"github.com/devforth/exceptic/internal/agentprompt"
	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/services"
	"github.com/devforth/exceptic/internal/storage/store"
)

// handlers holds what the handlers read; one per server. Data is reached
// only through the services.
type handlers struct {
	projects config.ProjectList
	services *services.All
}

// The choices of the issue and log filters, the lists' and the counts'.
var (
	issueFilterChoices = map[string][]string{"status": statusFilters, "level": config.Levels, "date_by": store.DateFields}
	logFilterChoices   = map[string][]string{"level": config.LogLevels}
)

func listIssueChoices() map[string][]string {
	choices := maps.Clone(issueFilterChoices)
	choices["sort"] = store.IssueSorts

	return choices
}

// logSearchTime is config.LogSearchTime as descriptions say it: "10s".
var logSearchTime = config.LogSearchTime.String()

// Endpoints is the catalog. To add an endpoint, add it here with its handler
// and its transports: REST, MCP and the web app pick it up. Descriptions say when to use an endpoint; the MCP
// instructions and skills hold the workflow. Called with nil arguments it
// serves only to read the definitions.
func Endpoints(projects config.ProjectList, all *services.All) []Endpoint {
	handler := &handlers{projects: projects, services: all}

	return append([]Endpoint{
		Define(Endpoint{
			Transports: AllTransports,
			Name:       "list_issues",
			Description: "List issues (errors grouped by cause) with event count and first/last seen. " +
				"Default: unresolved, most recently seen first, every project. The way to find errors without known IDs.",
			ReadOnly: true,
			Choices:  listIssueChoices(),
		}, handler.listIssues),
		Define(Endpoint{
			Transports: TransportREST | TransportMCP,
			Name:       agentprompt.GetIssueTool,
			Description: "Diagnose an issue: its latest event (or event_id) as the agent prompt of notifications, with the exception chain, " +
				fmt.Sprintf("stack frames with source, message, request, runtime, tags, breadcrumbs, up to %d logs of the request and the issue history.", relatedLogsLimit),
			ReadOnly: true,
		}, handler.getIssue),
		Define(Endpoint{
			Transports:  TransportREST | TransportMCP,
			Name:        "get_issues",
			Description: fmt.Sprintf("Summaries and current statuses of 1 to %d known issue IDs in one call, without event details.", store.MaxIssueBatch),
			ReadOnly:    true,
			MaxIDs:      store.MaxIssueBatch,
		}, handler.getIssues),
		Define(Endpoint{
			Transports:  AllTransports,
			Name:        "list_issue_events",
			Description: "List the stored events of an issue, newest first: time, level, environment, release and trace ID. Pass an event_id to get_issue to read one.",
			ReadOnly:    true,
		}, handler.listIssueEvents),
		Define(Endpoint{
			Transports:  TransportREST | TransportMCP,
			Name:        "get_event",
			Description: "Like get_issue, for an event ID the SDK reported to the application (with its project).",
			ReadOnly:    true,
		}, handler.getEvent),
		Define(Endpoint{
			Transports: AllTransports,
			Name:       "list_logs",
			Description: "Search logs, newest first. Pass trace_id (from get_issue) for the logs of one request or browser session. " +
				"A search stops after " + logSearchTime + ": then stopped is true, searched_to says how far back it got and next_cursor goes on from there; " +
				"narrow it (since/until, project, level) rather than paging far.",
			ReadOnly: true,
			Choices:  logFilterChoices,
		}, handler.listLogs),
		Define(Endpoint{
			Transports: AllTransports,
			Name:       "list_projects",
			Description: "List the monitored projects with their unresolved issue counts, DSNs (what a Sentry SDK is configured with to report to the project) " +
				fmt.Sprintf("and the logs and events the server did not store since the first of them (dropped; missing when none was dropped for %d days). ", int(store.DroppedQuiet.Hours()/24)) +
				"Not needed before list_issues: issue rows name their project.",
			ReadOnly: true,
		}, handler.listProjects),
		Define(Endpoint{
			Transports: TransportREST | TransportMCP,
			Name:       agentprompt.UpdateIssueStatusTool,
			Description: fmt.Sprintf("Set the status of 1 to %d issues in one atomic call: %s (%s), %s (%s) or %s (%s). "+
				"Returns the updated summaries.", store.MaxIssueBatch,
				store.StatusResolved, store.StatusMeanings[store.StatusResolved], store.StatusIgnored, store.StatusMeanings[store.StatusIgnored],
				store.StatusUnresolved, store.StatusMeanings[store.StatusUnresolved]),
			MaxIDs:     store.MaxIssueBatch,
			Idempotent: true,
			Choices:    map[string][]string{"status": store.IssueStatuses, "ignore_for": store.IgnoreDurations},
		}, handler.updateIssueStatus),

		Define(Endpoint{
			Transports:  TransportREST | TransportMCP,
			Name:        "delete_issue",
			Description: "Delete an issue with its events; if the error happens again it comes back as a new issue. Admins only.",
			Destructive: true,
			Admin:       true,
		}, handler.deleteIssue),

		// The web app only: its menu (open with a temporary password, so the app
		// can send the user to choose one), the storage of the Projects page,
		// the counts and choices of the lists and the issue page with its actions.
		Define(Endpoint{
			Name:        "count_issues",
			Description: "How many issues match the filters of list_issues.",
			ReadOnly:    true,
			Transports:  TransportUI,
			Choices:     issueFilterChoices,
		}, handler.countIssues),
		Define(Endpoint{
			Name:        "list_issue_levels",
			Description: "The levels some issue has, highest first: the choices of the level filter.",
			ReadOnly:    true,
			Transports:  TransportUI,
		}, handler.listIssueLevels),
		Define(Endpoint{
			Name:        "list_issue_projects",
			Description: "The projects some issue is in, by name: the choices of the project filter.",
			ReadOnly:    true,
			Transports:  TransportUI,
		}, handler.listIssueProjects),
		// Unredacted event data: never for an agent's model provider.
		Define(Endpoint{
			Name: "get_issue_details",
			Description: "An issue with its status history, newest events and one event (event_id, the latest by default) read for its page: " +
				"exceptions, frames, breadcrumbs, request, tags, user, contexts, related logs and the stored payload.",
			ReadOnly:   true,
			Transports: TransportUI,
		}, handler.getIssueDetails),
		// The issue list and page: the ones deleted meanwhile skipped; deleting
		// needs an admin (services.Issues).
		Define(Endpoint{
			Name:        "apply_issue_action",
			Description: "Resolve, ignore (for good, for a time or until a number of events more), reopen or delete issues, recorded in their history as the user.",
			Transports:  TransportUI,
			Choices:     map[string][]string{"action": services.IssueActions, "ignore_for": store.IgnoreDurations},
			MaxIDs:      services.MaxActionIssues,
		}, handler.applyIssueAction),
		Define(Endpoint{
			Name:                      "get_session",
			Description:               "The logged-in user, what they may do (administer, the roles they may give, every project or not), the app name, the unresolved issue count, the project colors by name and the user's theme.",
			ReadOnly:                  true,
			Transports:                TransportUI,
			OpenWithTemporaryPassword: true,
		}, handler.getSession),

		Define(Endpoint{
			Name: "count_logs",
			Description: "How many logs match the filters of list_logs, up to a limit (more says it was reached) or within " + logSearchTime +
				" (stopped, with searched_to); from_id bounds list_logs to what it searched.",
			ReadOnly:   true,
			Transports: TransportUI,
			Choices:    logFilterChoices,
		}, handler.countLogs),
		Define(Endpoint{
			Name:        "list_log_levels",
			Description: "The log levels some stored log has, highest first: the choices of the level filter.",
			ReadOnly:    true,
			Transports:  TransportUI,
		}, handler.listLogLevels),
		Define(Endpoint{
			Name:        "list_log_projects",
			Description: "The projects some stored log is in, by name: the choices of the project filter.",
			ReadOnly:    true,
			Transports:  TransportUI,
		}, handler.listLogProjects),
		// The logs list: chosen lines; not for agents, whose logs are for reading.
		Define(Endpoint{
			Name:        "delete_logs",
			Description: "Delete the chosen logs; logs deleted meanwhile are skipped. Admins only.",
			Transports:  TransportUI,
			Destructive: true,
			Admin:       true,
			MaxIDs:      services.MaxActionLogs,
		}, handler.deleteLogs),
		Define(Endpoint{
			Name:        "get_storage",
			Description: "How much the database holds, each project's part (or only one project's) and when it last received, its size limit (MAX_DATABASE_SIZE) and where the cleanup stops.",
			ReadOnly:    true,
			Transports:  TransportUI,
		}, handler.getStorage),
		Define(Endpoint{
			Name:        "list_cleanups",
			Description: "The latest runs of the cleanup by size, newest first, with the time of every step they ran and what each deleted.",
			ReadOnly:    true,
			Transports:  TransportUI | TransportREST,
		}, handler.listCleanups),
		Define(Endpoint{
			Name:        "get_project_setup",
			Description: "How to connect an app to a project: the SDK of each platform with its DSN, whether an app has connected (any request with its key) and whether the project has stored anything.",
			ReadOnly:    true,
			Transports:  TransportUI,
		}, handler.getProjectSetup),
		Define(Endpoint{
			Name:        "set_project_active",
			Description: "Pause or resume recording a project: while paused, what its apps send is answered but not stored (errors and logs), and nothing is notified.",
			Idempotent:  true, Transports: ActsAsUser, Confirm: true,
		}, handler.setProjectActive),
		Define(Endpoint{
			Name:        "reset_project_key",
			Description: "Give a project a new DSN: apps still using the old one are refused from now on and must be configured with the new one.",
			Transports:  TransportUI, Confirm: true,
		}, handler.resetProjectKey),
		Define(Endpoint{
			Name:        "get_project_defaults",
			Description: "What the form of a new project starts with: the color it would show, the levels recorded by default and the disk budget a share is of.",
			ReadOnly:    true,
			Transports:  TransportUI,
		}, handler.getProjectDefaults),

		// REST only: their output must not reach a model provider.
		Define(Endpoint{
			Name:        "get_event_payload",
			Description: "An event with its JSON as stored: credentials and parts that do not help a fix removed; thinned marks an old event whose details were removed.",
			ReadOnly:    true,
			Transports:  TransportREST,
		}, handler.getEventPayload),
		Define(Endpoint{
			Name:        "list_trace",
			Description: fmt.Sprintf("Events (without payloads) and logs of one trace, up to %d of each.", MaxLimit),
			ReadOnly:    true,
			Transports:  TransportREST,
		}, handler.listTrace),
	}, append(handler.management(), handler.auditEndpoints()...)...)
}
