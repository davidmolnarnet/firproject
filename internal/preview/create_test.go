package preview

import (
	"net/http"
	"net/url"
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
		{"list", "New task list"},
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

func TestCreateFormRejectsInvalidInputAndPreservesFields(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/", nil)
	csrf := getCSRF(t, page)
	response, page := request(t, client, http.MethodPost, web.URL+"/new", url.Values{
		"csrf": {csrf}, "parent": {"project"}, "kind": {"milestone"},
		"title": {"Release <unsafe>"}, "description": {"Keep this text"},
	})
	if response.StatusCode != http.StatusBadRequest || !strings.Contains(page, "due must be a valid") ||
		!strings.Contains(page, "Release &lt;unsafe&gt;") || !strings.Contains(page, "Keep this text") {
		t.Fatalf("invalid input not preserved: %d %s", response.StatusCode, page)
	}
	response, _ = request(t, client, http.MethodPost, web.URL+"/new", url.Values{
		"csrf": {csrf}, "parent": {"project"}, "kind": {"task"}, "title": {"Wrong parent"},
	})
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("task created outside a list: %d", response.StatusCode)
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
