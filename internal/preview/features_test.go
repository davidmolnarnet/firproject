package preview

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/davidmolnarnet/firproject/internal/content"
)

func TestMoveTaskStatusFromBoard(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/?view=board", nil)
	csrf := getCSRF(t, page)
	versionMatch := regexp.MustCompile(`name="revision" value="([^"]+)"`).FindStringSubmatch(page)
	if len(versionMatch) != 2 {
		t.Fatal("board is missing task revision")
	}
	version := versionMatch[1]

	response, _ := request(t, client, http.MethodPost, web.URL+"/move-status", url.Values{
		"csrf": {"wrong"}, "id": {"first"}, "status": {"done"},
	})
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("move without CSRF: %d", response.StatusCode)
	}
	response, _ = request(t, client, http.MethodPost, web.URL+"/move-status", url.Values{
		"csrf": {csrf}, "id": {"first"}, "status": {"invented"},
	})
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid status accepted: %d", response.StatusCode)
	}
	response, _ = request(t, client, http.MethodPost, web.URL+"/move-status", url.Values{
		"csrf": {csrf}, "id": {"first"}, "status": {"done"}, "revision": {version},
	})
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/?view=board" {
		t.Fatalf("status move failed: %d %q", response.StatusCode, response.Header.Get("Location"))
	}
	project, err := content.LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	item := findDocument(&project, "first")
	if item.Status != "done" {
		t.Fatalf("task status not updated: %q", item.Status)
	}
	_, page = request(t, client, http.MethodGet, web.URL+"/?view=board", nil)
	if !strings.Contains(page, `data-status="done"`) || !strings.Contains(page, `>Done <span>`) {
		t.Fatalf("board did not show moved task: %s", page)
	}
}

func TestBoardShowsImmediateTaskParent(t *testing.T) {
	project := content.Document{Metadata: content.Metadata{Type: "project", Title: "Project"}, Children: []content.Document{
		{Metadata: content.Metadata{Type: "task", Title: "Parent", Status: "open"}, Children: []content.Document{
			{Metadata: content.Metadata{Type: "task", Title: "Subtask", Status: "open"}},
		}},
	}}
	board := buildBoard(project)
	if len(board) == 0 || len(board[0].Tasks) != 2 || board[0].Tasks[0].ParentTitle != "Project" ||
		board[0].Tasks[1].ParentTitle != "Parent" {
		t.Fatalf("board lost parent context: %+v", board)
	}
}

func TestThemePreferenceAndCSRF(t *testing.T) {
	web, _, client, _, _ := testServer(t)
	signIn(t, client, web.URL)
	response, _ := request(t, client, http.MethodPost, web.URL+"/theme", url.Values{
		"csrf": {"wrong"}, "theme": {"dark"}, "id": {"first"},
	})
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("theme without CSRF: %d", response.StatusCode)
	}
}

func TestEditPlanningAndConflict(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	response, _ := request(t, client, http.MethodGet, web.URL+"/edit-planning?id=first", nil)
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("unauthenticated edit: %d", response.StatusCode)
	}
	signIn(t, client, web.URL)
	response, page := request(t, client, http.MethodGet, web.URL+"/edit-planning?id=first", nil)
	match := regexp.MustCompile(`name="revision" value="([^"]+)"`).FindStringSubmatch(page)
	if response.StatusCode != http.StatusOK || len(match) != 2 {
		t.Fatalf("edit form missing revision: %d %s", response.StatusCode, page)
	}
	values := url.Values{
		"csrf": {getCSRF(t, page)}, "id": {"first"}, "revision": {match[1]},
		"status": {"done"}, "priority": {"urgent"}, "severity": {"major"},
		"planned_start": {"2028-03-01"}, "planned_finish": {"2028-03-02"},
	}
	bad := url.Values{}
	for key, value := range values {
		bad[key] = value
	}
	bad.Set("csrf", "wrong")
	response, _ = request(t, client, http.MethodPost, web.URL+"/edit-planning", bad)
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("edit without CSRF: %d", response.StatusCode)
	}
	response, _ = request(t, client, http.MethodPost, web.URL+"/edit-planning", values)
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/?id=first" {
		t.Fatalf("edit failed: %d", response.StatusCode)
	}
	project, err := content.LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	item := findDocument(&project, "first")
	if item.Status != "done" || item.Priority != "urgent" || item.Severity != "major" ||
		item.PlannedStart != "2028-03-01" || item.PlannedFinish != "2028-03-02" {
		t.Fatalf("planning not saved: %+v", item)
	}
	values.Set("priority", "low")
	response, page = request(t, client, http.MethodPost, web.URL+"/edit-planning", values)
	if response.StatusCode != http.StatusConflict || !strings.Contains(page, "Your draft was not saved") ||
		!strings.Contains(page, `<option value="low" selected>`) {
		t.Fatalf("stale form not preserved: %d %s", response.StatusCode, page)
	}
	reviewed := regexp.MustCompile(`name="revision" value="([^"]+)"`).FindStringSubmatch(page)
	if len(reviewed) != 2 || !strings.Contains(page, "<dd>urgent</dd>") || !strings.Contains(page, "Save reviewed changes") {
		t.Fatal("latest planning was not available for in-app conflict resolution")
	}
	values.Set("revision", reviewed[1])
	response, _ = request(t, client, http.MethodPost, web.URL+"/edit-planning", values)
	if response.StatusCode != http.StatusSeeOther {
		t.Fatal("reviewed planning could not be saved")
	}
	_, page = request(t, client, http.MethodGet, web.URL+"/?view=board", nil)
	if !strings.Contains(page, "Done") || !strings.Contains(page, "First task") {
		t.Fatalf("board did not reflect status: %s", page)
	}
}
func TestThemePreferenceAfterSignIn(t *testing.T) {
	web, _, client, _, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	csrf := getCSRF(t, page)
	response, _ := request(t, client, http.MethodPost, web.URL+"/theme", url.Values{
		"csrf": {csrf}, "theme": {"dark"}, "id": {"first"},
	})
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/?id=first" {
		t.Fatalf("change theme: %d %q", response.StatusCode, response.Header.Get("Location"))
	}
	_, page = request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	if !strings.Contains(page, `data-theme="dark"`) || !strings.Contains(page, `<option value="dark" selected>`) {
		t.Fatalf("dark theme not applied: %s", page)
	}
	_, page = request(t, client, http.MethodGet, web.URL+"/login", nil)
	if !strings.Contains(page, `data-theme="dark"`) {
		t.Fatal("theme did not persist to login page")
	}
	response, _ = request(t, client, http.MethodPost, web.URL+"/theme", url.Values{
		"csrf": {csrf}, "theme": {"invalid"}, "id": {"first"},
	})
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid theme accepted: %d", response.StatusCode)
	}
	response, _ = request(t, client, http.MethodPost, web.URL+"/theme", url.Values{
		"csrf": {csrf}, "theme": {"system"}, "id": {"first"},
	})
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("reset theme: %d", response.StatusCode)
	}
	_, page = request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	if strings.Contains(page, `data-theme=`) {
		t.Fatal("system theme did not clear override")
	}
	response, _ = request(t, client, http.MethodPost, web.URL+"/theme", url.Values{
		"csrf": {csrf}, "theme": {"light"}, "view": {"board"},
	})
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/?view=board" {
		t.Fatalf("theme change did not preserve board: %d %q", response.StatusCode, response.Header.Get("Location"))
	}
	_, page = request(t, client, http.MethodGet, web.URL+"/?view=board", nil)
	if !strings.Contains(page, `data-theme="light"`) || !strings.Contains(page, `<option value="light" selected>`) {
		t.Fatal("light theme did not apply to board")
	}
	response, _ = request(t, client, http.MethodPost, web.URL+"/theme", url.Values{
		"csrf": {csrf}, "theme": {"dark"}, "view": {"https://example.com"},
	})
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid theme view accepted: %d", response.StatusCode)
	}
}

func TestBoardGroupsNestedTasksAndEscapesContent(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	subtask := filepath.Join(root, "features", "todo", "tasks", "first", "tasks", "nested")
	if err := os.MkdirAll(subtask, 0o755); err != nil {
		t.Fatal(err)
	}
	data := "---\ntype: task\nid: nested\ntitle: \"<script>nested</script>\"\nstatus: in-progress\ndue: 2028-03-02\n---\n"
	if err := os.WriteFile(filepath.Join(subtask, "task.md"), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	response, _ := request(t, client, http.MethodGet, web.URL+"/?view=board", nil)
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("board without login: %d", response.StatusCode)
	}
	signIn(t, client, web.URL)
	response, page := request(t, client, http.MethodGet, web.URL+"/?view=board", nil)
	for _, expected := range []string{"No status set", "First task", "In progress", "&lt;script&gt;nested&lt;/script&gt;", "To do", "2028-03-02", "/?view=board&amp;id=nested#item-details"} {
		if !strings.Contains(page, expected) {
			t.Errorf("board missing %q", expected)
		}
	}
	if response.StatusCode != http.StatusOK || strings.Contains(page, "<script>nested</script>") {
		t.Fatalf("board status or escaping incorrect: %d", response.StatusCode)
	}
	response, page = request(t, client, http.MethodGet, web.URL+"/?view=board&id=first", nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(page, "Task board") || !strings.Contains(page, "Task body") {
		t.Fatalf("board selection did not preserve the view and details: %d", response.StatusCode)
	}
	response, _ = request(t, client, http.MethodGet, web.URL+"/?view=board&id=missing", nil)
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("board accepted an unknown selection: %d", response.StatusCode)
	}
}

func TestWorkspaceNavigationKeepsAndIndicatesSelection(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	signIn(t, client, web.URL)
	_, version, err := content.ReadPlanning(root, "first")
	if err != nil {
		t.Fatal(err)
	}
	if err := content.UpdatePlanning(root, "first", version, content.PlanningFields{
		Status: "in-progress", Priority: "urgent", Severity: "critical", PlannedStart: "2028-02-29",
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, selectedLink string
	}{
		{"/?view=board&id=first", `class="board-card-link is-selected" href="/?view=board&amp;id=first#item-details" aria-current="true"`},
		{"/?view=gantt&id=first", `class="gantt-item is-selected" href="/?view=gantt&amp;id=first#item-details" aria-current="true"`},
		{"/?view=calendar&month=2028-02&id=first", `class="calendar-entry calendar-planned is-selected" href="/?view=calendar&amp;month=2028-02&amp;id=first#item-details" aria-current="true"`},
	} {
		t.Run(tc.path, func(t *testing.T) {
			response, page := request(t, client, http.MethodGet, web.URL+tc.path, nil)
			for _, expected := range []string{
				tc.selectedLink,
				`href="/?id=first"`, `href="/?view=board&amp;id=first"`, `href="/?view=gantt&amp;id=first"`,
				`data-status="in-progress">In progress`, `data-priority="urgent">urgent`, `data-severity="critical">critical`,
				`href="#workspace-main"`,
			} {
				if !strings.Contains(page, expected) {
					t.Errorf("workspace missing %q", expected)
				}
			}
			if response.StatusCode != http.StatusOK {
				t.Fatalf("workspace status: %d", response.StatusCode)
			}
		})
	}
	_, page := request(t, client, http.MethodGet, web.URL+"/?view=board", nil)
	if strings.Contains(page, `aria-current="true"`) || !strings.Contains(page, `href="/?view=gantt"`) {
		t.Fatal("unselected board invented an item selection")
	}
	if !strings.Contains(page, `Priority: urgent`) || !strings.Contains(page, `Severity: critical`) ||
		!strings.Contains(page, `No tasks in this status.`) {
		t.Fatal("board did not display task fields and empty statuses")
	}
}

func TestWorkspaceDisplaysCustomStatusSafely(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	task := filepath.Join(root, "features", "todo", "tasks", "first", "task.md")
	data := "---\ntype: task\nid: first\ntitle: First task\nstatus: \"legacy <review>\"\n---\n"
	if err := os.WriteFile(task, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	signIn(t, client, web.URL)
	response, page := request(t, client, http.MethodGet, web.URL+"/?view=board&id=first", nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(page, `data-status="legacy &lt;review&gt;">legacy &lt;review&gt;`) ||
		strings.Contains(page, "legacy <review>") {
		t.Fatal("custom status was lost or rendered unsafely")
	}
}

func TestBoardUsesWorkflowOrder(t *testing.T) {
	project := content.Document{Children: []content.Document{
		{Metadata: content.Metadata{Type: "task", Status: "done"}},
		{Metadata: content.Metadata{Type: "task", Status: "open"}},
		{Metadata: content.Metadata{Type: "task", Status: "in-progress"}},
		{Metadata: content.Metadata{Type: "task", Status: "legacy"}},
		{Metadata: content.Metadata{Type: "task"}},
	}}
	board := buildBoard(project)
	want := []string{"Open", "In progress", "Done", "legacy", "No status set"}
	if len(board) != len(want) {
		t.Fatalf("got %d columns, want %d", len(board), len(want))
	}
	for i := range want {
		if board[i].Status != want[i] {
			t.Errorf("column %d is %q, want %q", i, board[i].Status, want[i])
		}
	}
}

func TestHierarchyProvidesContextualCreateMenus(t *testing.T) {
	web, _, client, _, _ := testServer(t)
	signIn(t, client, web.URL)
	response, page := request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	for _, expected := range []string{
		`aria-current="page"`, `aria-label="Toggle children of To do"`,
		`aria-label="Add to First task"`, `/new?parent=first&amp;kind=task`, `>Subtask</span>`,
	} {
		if !strings.Contains(page, expected) {
			t.Errorf("hierarchy missing %q", expected)
		}
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("hierarchy status: %d", response.StatusCode)
	}
}

func TestCommentsAreDisplayedOnTheirOwner(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	dir := filepath.Join(root, "features", "todo", "tasks", "first", "comments", "note")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	comment := "---\ntype: comment\nid: note\nauthor: alice\ncreated: 2028-03-01T10:00:00Z\n---\n\nHello <script>comment</script>\n"
	if err := os.WriteFile(filepath.Join(dir, "comment.md"), []byte(comment), 0o644); err != nil {
		t.Fatal(err)
	}
	signIn(t, client, web.URL)
	response, page := request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(page, `<article class="comment" id="note">`) ||
		!strings.Contains(page, "alice") || !strings.Contains(page, "&lt;script&gt;comment&lt;/script&gt;") {
		t.Fatalf("comment missing or unescaped: %d %s", response.StatusCode, page)
	}
	if strings.Contains(page, `/?id=note`) || strings.Contains(page, "<script>comment</script>") {
		t.Fatal("comment is linked separately or not escaped")
	}
	response, _ = request(t, client, http.MethodGet, web.URL+"/?id=note", nil)
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("comment has separate page: %d", response.StatusCode)
	}
}

func uploadRequest(t *testing.T, client *http.Client, address, csrf, owner, filename string, data io.Reader, context ...url.Values) (*http.Response, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("csrf", csrf); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteField("id", owner); err != nil {
		t.Fatal(err)
	}
	for _, values := range context {
		for key, entries := range values {
			for _, entry := range entries {
				if err := writer.WriteField(key, entry); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(part, data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, address+"/upload", &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	result, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response, string(result)
}

func TestInspectorActionsPreserveWorkspaceContext(t *testing.T) {
	for _, endpoint := range []string{"edit-text", "edit-planning"} {
		t.Run(endpoint, func(t *testing.T) {
			web, _, client, _, _ := testServer(t)
			signIn(t, client, web.URL)
			response, page := request(t, client, http.MethodGet, web.URL+"/?view=calendar&month=2028-02&id=first", nil)
			if response.StatusCode != http.StatusOK || !strings.Contains(page, `href="/`+endpoint+`?id=first&amp;view=calendar&amp;month=2028-02"`) {
				t.Fatal("inspector editor link lost its calendar context")
			}
			response, page = request(t, client, http.MethodGet, web.URL+"/"+endpoint+"?id=first&view=calendar&month=2028-02", nil)
			revision := regexp.MustCompile(`name="revision" value="([^"]+)"`).FindStringSubmatch(page)
			if response.StatusCode != http.StatusOK || len(revision) != 2 || !strings.Contains(page, `name="month" value="2028-02"`) ||
				!strings.Contains(page, `href="/?view=calendar&amp;month=2028-02&amp;id=first"`) {
				t.Fatal("editor did not retain calendar context")
			}
			values := url.Values{
				"csrf": {getCSRF(t, page)}, "id": {"first"}, "view": {"calendar"}, "month": {"2028-02"},
				"revision": {"stale"}, "title": {"Draft title"}, "description": {"Draft description"}, "status": {"done"},
			}
			response, page = request(t, client, http.MethodPost, web.URL+"/"+endpoint, values)
			if response.StatusCode != http.StatusConflict || !strings.Contains(page, `name="month" value="2028-02"`) ||
				!strings.Contains(page, "Save reviewed changes") {
				t.Fatalf("conflict lost workspace context: %d", response.StatusCode)
			}
			values.Set("revision", regexp.MustCompile(`name="revision" value="([^"]+)"`).FindStringSubmatch(page)[1])
			response, _ = request(t, client, http.MethodPost, web.URL+"/"+endpoint, values)
			if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/?view=calendar&month=2028-02&id=first" {
				t.Fatalf("reviewed save lost workspace context: %d %q", response.StatusCode, response.Header.Get("Location"))
			}
		})
	}

	t.Run("comment time and upload", func(t *testing.T) {
		web, _, client, root, _ := testServer(t)
		signIn(t, client, web.URL)
		_, page := request(t, client, http.MethodGet, web.URL+"/?view=calendar&month=2028-02&id=first", nil)
		csrf := getCSRF(t, page)
		values := url.Values{"csrf": {csrf}, "id": {"first"}, "view": {"calendar"}, "month": {"2028-02"}, "body": {" "}}
		response, page := request(t, client, http.MethodPost, web.URL+"/comment", values)
		if response.StatusCode != http.StatusBadRequest || !strings.Contains(page, `name="month" value="2028-02"`) || !strings.Contains(page, "Calendar") {
			t.Fatal("invalid comment lost calendar context")
		}
		values.Set("body", "A comment")
		response, _ = request(t, client, http.MethodPost, web.URL+"/comment", values)
		if response.StatusCode != http.StatusSeeOther || !strings.HasPrefix(response.Header.Get("Location"), "/?view=calendar&month=2028-02&id=first#") {
			t.Fatal("comment redirect lost calendar context")
		}
		values.Set("action", "manual")
		values.Set("started", "invalid")
		response, page = request(t, client, http.MethodPost, web.URL+"/time", values)
		if response.StatusCode != http.StatusBadRequest || !strings.Contains(page, `name="month" value="2028-02"`) {
			t.Fatal("invalid time entry lost calendar context")
		}
		values.Set("action", "start")
		response, _ = request(t, client, http.MethodPost, web.URL+"/time", values)
		if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/?view=calendar&month=2028-02&id=first#time-tracking" {
			t.Fatal("timer redirect lost calendar context")
		}
		response, _ = uploadRequest(t, client, web.URL, csrf, "first", "test.txt", strings.NewReader("test"), values)
		if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/?view=calendar&month=2028-02&id=first" {
			t.Fatal("upload redirect lost calendar context")
		}
		project, err := content.LoadProject(root)
		if err != nil || len(findDocument(&project, "first").Children) != 2 {
			t.Fatalf("actions were not saved: %v", err)
		}
	})
}

func TestInspectorActionsRejectInvalidWorkspaceContext(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	values := url.Values{
		"csrf": {getCSRF(t, page)}, "id": {"first"}, "view": {"https://example.invalid"}, "body": {"must not save"},
		"title": {"must not save"}, "description": {"must not save"}, "action": {"start"},
	}
	for _, endpoint := range []string{"edit-text", "edit-planning", "comment", "time"} {
		response, _ := request(t, client, http.MethodPost, web.URL+"/"+endpoint, values)
		if response.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s accepted an invalid view: %d", endpoint, response.StatusCode)
		}
	}
	response, _ := uploadRequest(t, client, web.URL, values.Get("csrf"), "first", "test.txt", strings.NewReader("test"), values)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("upload accepted an invalid view: %d", response.StatusCode)
	}
	values.Set("view", "calendar")
	values.Set("month", "not-a-month")
	response, _ = request(t, client, http.MethodPost, web.URL+"/comment", values)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatal("invalid calendar month accepted")
	}
	project, err := content.LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	item := findDocument(&project, "first")
	if item.Title != "First task" || len(item.Children) != 0 {
		t.Fatal("invalid workspace context changed project content")
	}
	if _, _, active := content.ActiveTimer(project, "preview"); active {
		t.Fatal("invalid workspace context started a timer")
	}
}

func TestUploadAndDownloadAttachment(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	csrf := getCSRF(t, page)
	response, _ := uploadRequest(t, client, web.URL, "bad", "first", "hello.html", strings.NewReader("<script>bad</script>"))
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("upload without CSRF: %d", response.StatusCode)
	}
	response, body := uploadRequest(t, client, web.URL, csrf, "first", "hello.html", strings.NewReader("<script>bad</script>"))
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/?id=first" {
		t.Fatalf("upload: %d %s", response.StatusCode, body)
	}
	project, err := content.LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	task := findDocument(&project, "first")
	if task == nil || len(task.Children) != 1 || task.Children[0].Type != "attachment" {
		t.Fatalf("attachment not stored on task: %+v", task)
	}
	id := task.Children[0].ID
	_, page = request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	if !strings.Contains(page, "hello.html") || !strings.Contains(page, "/attachment?id="+id) ||
		strings.Contains(page, "/?id="+id) {
		t.Fatalf("attachment not displayed on task: %s", page)
	}
	response, body = request(t, client, http.MethodGet, web.URL+"/attachment?id="+id, nil)
	if response.StatusCode != http.StatusOK || body != "<script>bad</script>" ||
		response.Header.Get("Content-Type") != "application/octet-stream" ||
		!strings.HasPrefix(response.Header.Get("Content-Disposition"), "attachment;") ||
		response.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("unsafe or incorrect download: %d %v %q", response.StatusCode, response.Header, body)
	}
}

func TestUploadRejectsOversizeAndMissingOwner(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/", nil)
	csrf := getCSRF(t, page)
	response, _ := uploadRequest(t, client, web.URL, csrf, "project", "maximum.bin", bytes.NewReader(make([]byte, content.MaxAttachmentSize)))
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("10 MiB upload status: %d", response.StatusCode)
	}
	response, _ = uploadRequest(t, client, web.URL, csrf, "project", "large.bin", bytes.NewReader(make([]byte, content.MaxAttachmentSize+1)))
	if response.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized upload status: %d", response.StatusCode)
	}
	response, _ = uploadRequest(t, client, web.URL, csrf, "missing", "file.txt", strings.NewReader("data"))
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown owner status: %d", response.StatusCode)
	}
	if err := content.ValidateProject(root); err != nil {
		t.Fatalf("invalid project after failed uploads: %v", err)
	}
}

func TestAttachmentRoutesRequireAuthentication(t *testing.T) {
	web, _, client, _, _ := testServer(t)
	response, _ := uploadRequest(t, client, web.URL, "", "project", "file.txt", strings.NewReader("data"))
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/login" {
		t.Fatalf("unauthenticated upload: %d", response.StatusCode)
	}
	response, _ = request(t, client, http.MethodGet, web.URL+"/attachment?id=missing", nil)
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/login" {
		t.Fatalf("unauthenticated download: %d", response.StatusCode)
	}
}
