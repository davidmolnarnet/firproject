package preview

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidmolnarnet/firproject/internal/content"
)

func TestCreateHierarchyThroughPreview(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/", nil)
	csrf := getCSRF(t, page)
	parent := "project"
	for _, step := range []struct {
		kind  string
		title string
	}{
		{"epic", "New epic"},
		{"feature", "New feature"},
		{"task", "New task"},
		{"task", "New subtask"},
	} {
		response, body := request(t, client, http.MethodGet, web.URL+"/new?parent="+url.QueryEscape(parent)+"&kind="+step.kind, nil)
		if response.StatusCode != http.StatusOK || !strings.Contains(body, "Create ") {
			t.Fatalf("new %s form: %d %s", step.kind, response.StatusCode, body)
		}
		response, body = request(t, client, http.MethodPost, web.URL+"/new", url.Values{
			"csrf": {csrf}, "parent": {parent}, "kind": {step.kind},
			"title": {step.title}, "description": {"A description"},
		})
		if response.StatusCode != http.StatusSeeOther {
			t.Fatalf("create %s: %d %s", step.kind, response.StatusCode, body)
		}
		location, err := url.Parse(response.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		parent = location.Query().Get("id")
		if parent == "" {
			t.Fatalf("missing new item ID in %q", location)
		}
	}
	project, err := content.LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	item := findDocument(&project, parent)
	if item == nil || item.Title != "New subtask" || item.Status != "open" {
		t.Fatalf("unexpected created subtask: %+v", item)
	}
	response, page := request(t, client, http.MethodGet, web.URL+"/?id="+url.QueryEscape(parent), nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(page, "New subtask") {
		t.Fatalf("new item is not browsable: %d %s", response.StatusCode, page)
	}
}

func TestCreateDirectProjectFeatureAndTask(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/", nil)
	csrf := getCSRF(t, page)
	for _, kind := range []string{"feature", "task"} {
		response, body := request(t, client, http.MethodPost, web.URL+"/new", url.Values{
			"csrf": {csrf}, "parent": {"project"}, "kind": {kind}, "title": {"Direct " + kind},
		})
		if response.StatusCode != http.StatusSeeOther {
			t.Fatalf("direct %s creation: %d %s", kind, response.StatusCode, body)
		}
	}
	project, err := content.LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, item := range project.Children {
		found[item.Title] = true
	}
	if !found["Direct feature"] || !found["Direct task"] {
		t.Fatalf("direct items missing from project: %+v", project.Children)
	}
}

func TestCreateFromCalendarKeepsWorkspaceContext(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/?view=calendar&month=2028-02&id=first", nil)
	if !strings.Contains(page, `/new?parent=first&amp;kind=task&amp;view=calendar&amp;month=2028-02`) {
		t.Fatal("create menu lost calendar context")
	}
	response, page := request(t, client, http.MethodGet, web.URL+"/new?parent=first&kind=task&view=calendar&month=2028-02", nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(page, `name="month" value="2028-02"`) ||
		!strings.Contains(page, `href="/?view=calendar&amp;month=2028-02&amp;id=first"`) {
		t.Fatal("create form lost calendar context")
	}
	values := url.Values{
		"csrf": {getCSRF(t, page)}, "parent": {"first"}, "kind": {"task"}, "view": {"calendar"}, "month": {"2028-02"},
	}
	response, page = request(t, client, http.MethodPost, web.URL+"/new", values)
	if response.StatusCode != http.StatusBadRequest || !strings.Contains(page, `name="month" value="2028-02"`) {
		t.Fatal("invalid create form lost calendar context")
	}
	values.Set("title", "New subtask")
	values.Set("view", "invalid")
	response, _ = request(t, client, http.MethodPost, web.URL+"/new", values)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatal("invalid context accepted")
	}
	project, err := content.LoadProject(root)
	if err != nil || len(findDocument(&project, "first").Children) != 0 {
		t.Fatal("invalid context created an item")
	}
	values.Set("view", "calendar")
	response, _ = request(t, client, http.MethodPost, web.URL+"/new", values)
	location, err := url.Parse(response.Header.Get("Location"))
	if response.StatusCode != http.StatusSeeOther || err != nil || location.Query().Get("view") != "calendar" ||
		location.Query().Get("month") != "2028-02" || location.Query().Get("id") == "" {
		t.Fatalf("create redirect lost calendar context: %d %q", response.StatusCode, response.Header.Get("Location"))
	}
}

func TestCreateFormRejectsInvalidInputAndPreservesFields(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/", nil)
	csrf := getCSRF(t, page)
	response, page := request(t, client, http.MethodPost, web.URL+"/new", url.Values{
		"csrf": {csrf}, "parent": {"project"}, "kind": {"milestone"},
		"title": {"Release <unsafe>"}, "description": {"\nKeep this text"},
	})
	if response.StatusCode != http.StatusBadRequest || !strings.Contains(page, "due must be a valid") ||
		!strings.Contains(page, "Release &lt;unsafe&gt;") ||
		!strings.Contains(page, "<textarea id=\"description\" name=\"description\" rows=\"6\">\n\nKeep this text") {
		t.Fatalf("invalid input not preserved: %d %s", response.StatusCode, page)
	}
	response, _ = request(t, client, http.MethodPost, web.URL+"/new", url.Values{
		"csrf": {csrf}, "parent": {"project"}, "kind": {"list"}, "title": {"Old task list"},
	})
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("legacy task list was created: %d", response.StatusCode)
	}
	response, _ = request(t, client, http.MethodPost, web.URL+"/new", url.Values{
		"csrf": {"bad"}, "parent": {"project"}, "kind": {"epic"}, "title": {"No token"},
	})
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("creation without CSRF: %d", response.StatusCode)
	}
	if err := content.ValidateProject(root); err != nil {
		t.Fatalf("project invalid after rejected requests: %v", err)
	}
}

func TestCreateDraftSurvivesProjectReadFailure(t *testing.T) {
	web, _, client, root, logs := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/new?parent=first&kind=task&view=calendar&month=2028-02", nil)
	values := url.Values{
		"csrf": {getCSRF(t, page)}, "parent": {"first"}, "kind": {"task"}, "view": {"calendar"}, "month": {"2028-02"},
		"title": {"Draft <task>"}, "description": {"\nDraft <description>"}, "priority": {"high"}, "due": {"2028-02-20"},
	}
	stage := filepath.Join(root, ".fir-edit-private")
	if err := os.WriteFile(stage, []byte("unpublished"), 0o600); err != nil {
		t.Fatal(err)
	}
	response, page := request(t, client, http.MethodPost, web.URL+"/new", values)
	for _, expected := range []string{
		writeRecoveryNotice, `value="Draft &lt;task&gt;"`, "<textarea id=\"description\" name=\"description\" rows=\"6\">\n\nDraft &lt;description&gt;",
		`<option value="high" selected>`, `value="2028-02-20"`, `name="month" value="2028-02"`, `name="csrf" value="` + values.Get("csrf") + `"`,
	} {
		if !strings.Contains(page, expected) {
			t.Errorf("error form missing %q", expected)
		}
	}
	if response.StatusCode != http.StatusInternalServerError || strings.Contains(page, filepath.Base(stage)) || !strings.Contains(logs.String(), "possible interrupted write") {
		t.Fatalf("read failure hidden or exposed private details: %d %s", response.StatusCode, page)
	}
	if err := os.Rename(stage, filepath.Join(t.TempDir(), "preserved")); err != nil {
		t.Fatal(err)
	}
	response, _ = request(t, client, http.MethodPost, web.URL+"/new", values)
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("draft could not be created after recovery: %d", response.StatusCode)
	}
	project, err := content.LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	children := findDocument(&project, "first").Children
	if len(children) != 1 || children[0].Title != "Draft <task>" ||
		children[0].Description != "\n\nDraft <description>\n" || children[0].Priority != "high" || children[0].Due != "2028-02-20" {
		t.Fatalf("recovered draft changed or was duplicated: %+v", children)
	}
}

func TestCreateDraftSurvivesSaveFailure(t *testing.T) {
	web, _, client, root, logs := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/new?parent=first&kind=task", nil)
	values := url.Values{"csrf": {getCSRF(t, page)}, "parent": {"first"}, "kind": {"task"}, "title": {"Retained title"}, "description": {"Retained body"}}
	dir := filepath.Join(root, "features", "todo", "tasks", "first")
	restore := makeDirectoryReadOnly(t, dir)
	response, page := request(t, client, http.MethodPost, web.URL+"/new", values)
	if response.StatusCode != http.StatusInternalServerError || !strings.Contains(page, createDraftUnavailable) ||
		!strings.Contains(page, `value="Retained title"`) || !strings.Contains(page, "Retained body") ||
		strings.Contains(page, dir) || !strings.Contains(logs.String(), "create item") {
		t.Fatalf("save failure lost draft or exposed internal details: %d %s", response.StatusCode, page)
	}
	project, err := content.LoadProject(root)
	if err != nil || len(findDocument(&project, "first").Children) != 0 {
		t.Fatalf("failed creation changed project: %v", err)
	}
	restore()
	response, _ = request(t, client, http.MethodPost, web.URL+"/new", values)
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("draft could not be created after error: %d", response.StatusCode)
	}
	project, err = content.LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	children := findDocument(&project, "first").Children
	if len(children) != 1 || children[0].Title != "Retained title" || !strings.Contains(children[0].Description, "Retained body") {
		t.Fatalf("retried creation did not preserve draft: %+v", children)
	}
}

func TestCreateDraftSurvivesMissingOrInvalidParent(t *testing.T) {
	web, _, client, _, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/", nil)
	for _, tc := range []struct {
		parent string
		kind   string
		status int
	}{
		{"missing", "task", http.StatusNotFound},
		{"first", "epic", http.StatusBadRequest},
	} {
		response, page := request(t, client, http.MethodPost, web.URL+"/new", url.Values{
			"csrf": {getCSRF(t, page)}, "parent": {tc.parent}, "kind": {tc.kind}, "title": {"Retained <draft>"},
		})
		if response.StatusCode != tc.status || !strings.Contains(page, "Your draft is retained below.") ||
			!strings.Contains(page, `value="Retained &lt;draft&gt;"`) {
			t.Errorf("parent %s lost draft: %d %s", tc.parent, response.StatusCode, page)
		}
	}
}

func TestCreateRequiresAuthentication(t *testing.T) {
	web, _, client, _, _ := testServer(t)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		response, _ := request(t, client, method, web.URL+"/new?parent=project&kind=epic", nil)
		if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/login" {
			t.Fatalf("%s without login: %d", method, response.StatusCode)
		}
	}
}

func TestCreateDatedItems(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/", nil)
	csrf := getCSRF(t, page)
	for _, fields := range []url.Values{
		{"csrf": {csrf}, "parent": {"project"}, "kind": {"milestone"}, "title": {"Release"}, "due": {"2028-03-01"}},
		{"csrf": {csrf}, "parent": {"project"}, "kind": {"event"}, "title": {"Meeting"}, "start": {"2028-03-01T10:00:00+01:00"}, "end": {"2028-03-01T11:00:00+01:00"}},
	} {
		response, body := request(t, client, http.MethodPost, web.URL+"/new", fields)
		if response.StatusCode != http.StatusSeeOther {
			t.Fatalf("create %s: %d %s", fields.Get("kind"), response.StatusCode, body)
		}
	}
	project, err := content.LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	var milestone, event bool
	for _, child := range project.Children {
		milestone = milestone || (child.Type == "milestone" && child.Due == "2028-03-01")
		event = event || (child.Type == "event" && child.Start == "2028-03-01T10:00:00+01:00" && child.End == "2028-03-01T11:00:00+01:00")
	}
	if !milestone || !event {
		t.Fatalf("dated items missing: %+v", project.Children)
	}
}

func TestCreateWithPlanningFields(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/new?parent=project&kind=epic", nil)
	values := url.Values{
		"csrf": {getCSRF(t, page)}, "parent": {"project"}, "kind": {"epic"}, "title": {"Planning"},
		"status": {""}, "priority": {"medium"}, "severity": {"critical"},
		"planned_start": {"2028-03-01"}, "planned_finish": {"2028-03-05"},
	}
	response, body := request(t, client, http.MethodPost, web.URL+"/new", values)
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("create with planning: %d %s", response.StatusCode, body)
	}
	location, err := url.Parse(response.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	project, err := content.LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	item := findDocument(&project, location.Query().Get("id"))
	if item == nil || item.Status != "" || item.Priority != "medium" || item.Severity != "critical" ||
		item.PlannedStart != "2028-03-01" || item.PlannedFinish != "2028-03-05" {
		t.Fatalf("planning fields not saved: %+v", item)
	}
	values.Set("planned_finish", "2028-02-29")
	response, page = request(t, client, http.MethodPost, web.URL+"/new", values)
	if response.StatusCode != http.StatusBadRequest || !strings.Contains(page, "planned finish date must not precede") ||
		!strings.Contains(page, `value="2028-02-29"`) {
		t.Fatalf("invalid date not rejected or retained: %d %s", response.StatusCode, page)
	}
}
