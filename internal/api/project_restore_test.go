package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/api"
	"github.com/devforth/exceptic/internal/fixtures"
	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/store"
)

// projectLabels reads a list of names (list_issue_projects, list_log_projects).
func (user uiUser) projectLabels(target string) []string {
	user.server.t.Helper()

	var names struct {
		Projects []string `json:"projects"`
	}

	user.read(target, &names)

	return names.Projects
}

// rowProjects are the projects of a list's rows, each once.
func (user uiUser) rowProjects(target string) []string {
	user.server.t.Helper()

	var rows struct {
		Items []struct {
			Project string `json:"project"`
		} `json:"items"`
	}

	user.read(target, &rows)

	var names []string

	for _, row := range rows.Items {
		if !slices.Contains(names, row.Project) {
			names = append(names, row.Project)
		}
	}

	slices.Sort(names)

	return names
}

// sendFrontend sends an event with the frontend DSN and returns the status.
func (server *restServer) sendFrontend() int {
	server.t.Helper()

	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/2/envelope/?sentry_key="+fixtures.BrowserKey, strings.NewReader("{}\n{\"type\":\"event\"}\n{\"message\":\"frontend again\"}"))
	server.handler.ServeHTTP(response, request)
	waitStored(server.t, server.app)

	return response.Code
}

// A deleted project's issues and logs stay listed to an admin as "name (deleted)", filtered
// by that label until they are gone; its settings are not found.
func TestDeletedProjectDataStaysVisible(t *testing.T) {
	server := newRESTServer(t)
	data := seedProjects(t, server.database)
	admin := server.webUser(store.RoleAdmin, false)

	admin.request(http.MethodPost, "delete_project", `{"project":"frontend"}`, &struct{}{})

	if got := admin.rowProjects("list_issues?status=all"); !slices.Equal(got, []string{"backend", "frontend (deleted)"}) {
		t.Errorf("list_issues projects: %v", got)
	}

	if got := admin.rowProjects("list_logs"); !slices.Equal(got, []string{"backend", "frontend (deleted)"}) {
		t.Errorf("list_logs projects: %v", got)
	}

	for _, target := range []string{"list_issue_projects", "list_log_projects"} {
		if got := admin.projectLabels(target); !slices.Equal(got, []string{"backend", "frontend (deleted)"}) {
			t.Errorf("%s: %v", target, got)
		}
	}

	filter := url.Values{"project": {"frontend (deleted)"}, "status": {"all"}}.Encode()

	if got := admin.issueIDs(filter); !slices.Equal(got, []string{data.frontendIssue}) {
		t.Errorf("filtered by the deleted project: %v", got)
	}

	for change, body := range map[string]string{"update_project": `{"project":"2","color":"#123456"}`, "set_project_active": `{"project":"2","active":true}`} {
		if response := admin.call(http.MethodPost, change, body); response.Code != http.StatusNotFound {
			t.Errorf("%s of a deleted project: %d %s", change, response.Code, response.Body)
		}
	}

	// Once its issues and logs are deleted, the filters no longer offer it.
	if code := admin.act("delete", data.frontendIssue); code != http.StatusOK {
		t.Fatalf("delete its issue: %d", code)
	}

	var logs struct {
		Items []struct {
			ID      int64  `json:"id"`
			Project string `json:"project"`
		} `json:"items"`
	}

	admin.read("list_logs?"+url.Values{"project": {"frontend (deleted)"}}.Encode(), &logs)

	ids := make([]int64, 0, len(logs.Items))

	for _, row := range logs.Items {
		ids = append(ids, row.ID)
	}

	body, err := json.Marshal(map[string]any{"log_ids": ids})

	if err != nil {
		t.Fatal(err)
	}

	admin.request(http.MethodPost, "delete_logs", string(body), &struct{}{})

	for _, target := range []string{"list_issue_projects", "list_log_projects"} {
		if got := admin.projectLabels(target); !slices.Equal(got, []string{"backend"}) {
			t.Errorf("%s without its records: %v", target, got)
		}
	}
}

// A restore is an admin's: it brings back the project, its DSN and the
// access of the users who had it; a taken name asks for another.
func TestRestoreProject(t *testing.T) {
	server := newRESTServer(t)
	seedProjects(t, server.database)
	admin := server.webUser(store.RoleAdmin, false)
	limited := server.webUserWith(store.RoleUser, store.OnlyProjects(1, 2))

	admin.request(http.MethodPost, "delete_project", `{"project":"frontend"}`, &struct{}{})

	if code := server.sendFrontend(); code != http.StatusForbidden {
		t.Errorf("the deleted project's DSN: %d", code)
	}

	if access := server.storedAccess(limited.id); !sameAccess(access, store.OnlyProjects(1)) {
		t.Errorf("access after the delete: %+v", access)
	}

	var deleted struct {
		Items []struct {
			ID        int       `json:"id"`
			Label     string    `json:"label"`
			DeletedAt time.Time `json:"deleted_at"`
			PurgeAt   time.Time `json:"purge_at"`
			SizeBytes int64     `json:"size_bytes"`
		} `json:"items"`
	}

	admin.read("list_deleted_projects", &deleted)

	if len(deleted.Items) != 1 || deleted.Items[0].ID != 2 || deleted.Items[0].Label != "frontend (deleted)" ||
		!deleted.Items[0].PurgeAt.Equal(deleted.Items[0].DeletedAt.Add(config.DeletedProjectKeep)) || deleted.Items[0].SizeBytes <= 0 {
		t.Errorf("list_deleted_projects: %+v", deleted.Items)
	}

	for _, name := range []string{"list_deleted_projects", "restore_project"} {
		method := http.MethodPost

		if name == "list_deleted_projects" {
			method = http.MethodGet
		}

		if response := limited.call(method, name, `{"project":"2"}`); response.Code != http.StatusForbidden {
			t.Errorf("%s as a user: %d %s", name, response.Code, response.Body)
		}
	}

	if response := admin.call(http.MethodPost, "restore_project", `{"project":"backend"}`); response.Code != http.StatusNotFound {
		t.Errorf("restore of a current project: %d %s", response.Code, response.Body)
	}

	// The name was freed at the delete; taken meanwhile, the restore asks for another.
	admin.request(http.MethodPost, "create_project", `{"name":"frontend"}`, &struct{}{})

	response := admin.call(http.MethodPost, "restore_project", `{"project":"2"}`)

	var refused api.ErrorBody

	if err := json.Unmarshal(response.Body.Bytes(), &refused); err != nil || response.Code != http.StatusConflict || !strings.Contains(refused.Fields["name"], "took this name") {
		t.Errorf("restore under a taken name: %d %s", response.Code, response.Body)
	}

	var restored struct {
		Done string `json:"done"`
	}

	admin.request(http.MethodPost, "restore_project", `{"project":"2","name":"frontend-old"}`, &restored)

	if !strings.Contains(restored.Done, "old DSN works again") {
		t.Errorf("restore answer: %q", restored.Done)
	}

	if access := server.storedAccess(limited.id); !sameAccess(access, store.OnlyProjects(1, 2)) {
		t.Errorf("access after the restore: %+v", access)
	}

	if code := server.sendFrontend(); code != http.StatusOK {
		t.Errorf("the restored project's DSN: %d", code)
	}

	if got := limited.rowProjects("list_issues?status=all"); !slices.Equal(got, []string{"backend", "frontend-old"}) {
		t.Errorf("the limited user's issues after the restore: %v", got)
	}
}

// Old records name a deleted project "name (deleted)", and "#<id>" once
// its purge, which the audit log does not record, deleted it.
func TestDeletedProjectInOldRecords(t *testing.T) {
	server := newRESTServer(t)
	seedProjects(t, server.database)
	admin := server.webUser(store.RoleAdmin, false)
	ctx := context.Background()

	destination, err := server.database.CreateDestination(ctx, store.Destination{Type: "slack", Verified: true}, time.Now())

	if err != nil {
		t.Fatal(err)
	}

	connection, err := server.database.CreateConnection(ctx, store.Connection{Name: "ops", DestinationID: destination, AllProjects: true, Levels: []string{"error"}}, time.Now())

	if err != nil {
		t.Fatal(err)
	}

	payload := `{"Kind":"new_issue","ProjectID":2,"Project":"frontend","IssueID":"k3x9q2mf","Title":"Frontend error"}`

	if err := server.database.EnqueueOutbox(ctx, []string{connection}, []int{2}, "notification", []byte(payload), time.Now()); err != nil {
		t.Fatal(err)
	}

	admin.request(http.MethodPost, "delete_project", `{"project":"frontend"}`, &struct{}{})

	labels := func() (audit, delivery string) {
		var entries struct {
			Items []struct {
				Action   string   `json:"action"`
				Projects []string `json:"projects"`
			} `json:"items"`
		}

		admin.read("list_audit", &entries)

		var deliveries struct {
			Items []struct {
				Project string `json:"project"`
			} `json:"items"`
		}

		admin.read("list_deliveries", &deliveries)

		if len(entries.Items) != 1 || len(entries.Items[0].Projects) != 1 || len(deliveries.Items) != 1 {
			t.Fatalf("audit %+v, deliveries %+v", entries.Items, deliveries.Items)
		}

		return entries.Items[0].Projects[0], deliveries.Items[0].Project
	}

	if audit, delivery := labels(); audit != "frontend (deleted)" || delivery != "frontend (deleted)" {
		t.Errorf("while deleted: audit %q, delivery %q", audit, delivery)
	}

	server.database.SetClock(func() time.Time { return time.Now().Add(config.DeletedProjectKeep) })
	t.Cleanup(func() { server.database.SetClock(time.Now) })

	if err := server.database.PurgeProjects(ctx); err != nil {
		t.Fatal(err)
	}

	if audit, delivery := labels(); audit != "#2" || delivery != "#2" {
		t.Errorf("once purged: audit %q, delivery %q", audit, delivery)
	}
}
