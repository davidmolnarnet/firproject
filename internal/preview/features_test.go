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
	subtask := filepath.Join(root, "lists", "todo", "tasks", "first", "tasks", "nested")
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
	for _, expected := range []string{"No status set", "First task", "In progress", "&lt;script&gt;nested&lt;/script&gt;", "To do", "2028-03-02", "/?id=nested"} {
		if !strings.Contains(page, expected) {
			t.Errorf("board missing %q", expected)
		}
	}
	if response.StatusCode != http.StatusOK || strings.Contains(page, "<script>nested</script>") {
		t.Fatalf("board status or escaping incorrect: %d", response.StatusCode)
	}
	response, _ = request(t, client, http.MethodGet, web.URL+"/?view=board&id=first", nil)
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("ambiguous board view accepted: %d", response.StatusCode)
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
	dir := filepath.Join(root, "lists", "todo", "tasks", "first", "comments", "note")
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

func uploadRequest(t *testing.T, client *http.Client, address, csrf, owner, filename string, data io.Reader) (*http.Response, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("csrf", csrf); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteField("id", owner); err != nil {
		t.Fatal(err)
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
