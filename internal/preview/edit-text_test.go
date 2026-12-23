package preview

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/davidmolnarnet/firproject/internal/content"
)

func TestInlineEditorsRetainContextAndHandleConflicts(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	signIn(t, client, web.URL)
	item, version, err := content.ReadPlanning(root, "first")
	if err != nil {
		t.Fatal(err)
	}
	response, page := request(t, client, http.MethodGet, web.URL+"/?view=calendar&month=2028-02&id=first", nil)
	for _, expected := range []string{
		`action="/edit-text"`, `action="/edit-planning"`, `name="revision" value="` + version + `"`,
		`name="month" value="2028-02"`, "Edit planning here", "Edit title and description here",
		"<textarea id=\"inline-description\" name=\"description\" rows=\"8\">\n\nTask body",
	} {
		if !strings.Contains(page, expected) {
			t.Errorf("inline editor missing %q", expected)
		}
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("workspace status: %d", response.StatusCode)
	}
	values := url.Values{
		"csrf": {getCSRF(t, page)}, "id": {"first"}, "view": {"calendar"}, "month": {"2028-02"},
		"revision": {version}, "title": {"Updated title"}, "description": {strings.ReplaceAll(item.Description, "\n", "\r\n")},
	}
	response, _ = request(t, client, http.MethodPost, web.URL+"/edit-text", values)
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/?view=calendar&month=2028-02&id=first" {
		t.Fatalf("inline text save lost context: %d %q", response.StatusCode, response.Header.Get("Location"))
	}
	updated, _, err := content.ReadPlanning(root, "first")
	if err != nil || updated.Title != "Updated title" || updated.Description != item.Description {
		t.Fatalf("title-only edit changed the description: %q, %v", updated.Description, err)
	}
	values.Set("status", "done")
	response, page = request(t, client, http.MethodPost, web.URL+"/edit-planning", values)
	if response.StatusCode != http.StatusConflict || !strings.Contains(page, "Save reviewed changes") ||
		!strings.Contains(page, `<option value="done" selected>`) || !strings.Contains(page, `name="month" value="2028-02"`) {
		t.Fatal("stale inline planning draft was not preserved for review")
	}
	reviewed := regexp.MustCompile(`name="revision" value="([^"]+)"`).FindStringSubmatch(page)
	if len(reviewed) != 2 {
		t.Fatal("review form is missing a revision")
	}
	values.Set("revision", reviewed[1])
	response, _ = request(t, client, http.MethodPost, web.URL+"/edit-planning", values)
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/?view=calendar&month=2028-02&id=first" {
		t.Fatal("reviewed planning could not be saved in its original view")
	}
	updated, _, err = content.ReadPlanning(root, "first")
	if err != nil || updated.Status != "done" || updated.Title != "Updated title" || updated.Description != item.Description {
		t.Fatalf("reviewed planning changed unrelated content: %+v, %v", updated, err)
	}
}

func TestTextEditorsPreserveUnchangedNewlines(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"LF", "\nFirst line\nSecond line\n"},
		{"CRLF", "\r\nFirst line\r\nSecond line\r\n"},
		{"mixed", "\r\nFirst line\nSecond line\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			web, _, client, root, _ := testServer(t)
			path := filepath.Join(root, "features", "todo", "tasks", "first", "task.md")
			if err := os.WriteFile(path, []byte("---\ntype: task\nid: first\ntitle: First task\n---\n"+tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			signIn(t, client, web.URL)
			_, page := request(t, client, http.MethodGet, web.URL+"/edit-text?id=first", nil)
			if !strings.Contains(page, "<textarea id=\"description\" name=\"description\" rows=\"10\">\n") {
				t.Fatal("text editor is missing the leading-newline safeguard")
			}
			revision := regexp.MustCompile(`name="revision" value="([^"]+)"`).FindStringSubmatch(page)
			if len(revision) != 2 {
				t.Fatal("missing revision")
			}
			browserBody := strings.ReplaceAll(normalizeFormNewlines(tc.body), "\n", "\r\n")
			response, _ := request(t, client, http.MethodPost, web.URL+"/edit-text", url.Values{
				"csrf": {getCSRF(t, page)}, "id": {"first"}, "revision": {revision[1]},
				"title": {"Changed title"}, "description": {browserBody},
			})
			if response.StatusCode != http.StatusSeeOther {
				t.Fatalf("title-only edit failed: %d", response.StatusCode)
			}
			item, _, err := content.ReadPlanning(root, "first")
			if err != nil || item.Description != tc.body {
				t.Fatalf("description newlines changed: got %q, want %q (%v)", item.Description, tc.body, err)
			}
		})
	}
}

func TestEditDraftsSurviveReadFailureAndStillCheckConflicts(t *testing.T) {
	for _, kind := range []string{"text", "planning"} {
		t.Run(kind, func(t *testing.T) {
			web, _, client, root, logs := testServer(t)
			signIn(t, client, web.URL)
			item, revision, err := content.ReadPlanning(root, "first")
			if err != nil {
				t.Fatal(err)
			}
			_, page := request(t, client, http.MethodGet, web.URL+"/?view=calendar&month=2028-02&id=first", nil)
			values := url.Values{
				"csrf": {getCSRF(t, page)}, "id": {"first"}, "revision": {revision},
				"view": {"calendar"}, "month": {"2028-02"},
			}
			route := "/edit-text"
			expected := []string{`value="Draft &lt;title&gt;"`, "<textarea id=\"description\" name=\"description\" rows=\"10\">\n\nDraft &lt;body&gt;"}
			if kind == "text" {
				values.Set("title", "Draft <title>")
				values.Set("description", "\nDraft <body>")
			} else {
				route = "/edit-planning"
				values.Set("status", "done")
				values.Set("priority", "high")
				values.Set("planned_start", "2028-02-01")
				expected = []string{`<option value="done" selected>`, `<option value="high" selected>`, `value="2028-02-01"`}
			}
			stage := filepath.Join(root, ".fir-edit-private")
			if err := os.WriteFile(stage, []byte("unpublished"), 0o600); err != nil {
				t.Fatal(err)
			}
			response, page := request(t, client, http.MethodPost, web.URL+route, values)
			if response.StatusCode != http.StatusInternalServerError || !strings.Contains(page, writeRecoveryNotice) ||
				strings.Contains(page, filepath.Base(stage)) || !strings.Contains(page, `name="revision" value="`+revision+`"`) ||
				!strings.Contains(page, `name="month" value="2028-02"`) || !strings.Contains(page, `name="csrf" value="`+values.Get("csrf")+`"`) {
				t.Fatalf("read failure lost draft or exposed internal details: %d %s", response.StatusCode, page)
			}
			for _, value := range expected {
				if !strings.Contains(page, value) {
					t.Errorf("draft field missing %q", value)
				}
			}
			if !strings.Contains(logs.String(), "possible interrupted write") {
				t.Fatal("read failure was not logged")
			}
			if err := os.Rename(stage, filepath.Join(t.TempDir(), "preserved")); err != nil {
				t.Fatal(err)
			}
			if err := content.UpdateText(root, "first", revision, "Other editor", item.Description); err != nil {
				t.Fatal(err)
			}
			response, page = request(t, client, http.MethodPost, web.URL+route, values)
			if response.StatusCode != http.StatusConflict || !strings.Contains(page, "Latest saved values") ||
				!strings.Contains(page, "Save reviewed changes") {
				t.Fatal("retry bypassed concurrent-change review")
			}
			for _, value := range expected {
				if !strings.Contains(page, value) {
					t.Errorf("review lost draft field %q", value)
				}
			}
			reviewed := regexp.MustCompile(`name="revision" value="([^"]+)"`).FindStringSubmatch(page)
			if len(reviewed) != 2 || reviewed[1] == revision {
				t.Fatal("review did not expose the latest revision")
			}
			values.Set("revision", reviewed[1])
			response, _ = request(t, client, http.MethodPost, web.URL+route, values)
			if response.StatusCode != http.StatusSeeOther {
				t.Fatalf("reviewed draft could not be saved: %d", response.StatusCode)
			}
			saved, _, err := content.ReadPlanning(root, "first")
			if err != nil {
				t.Fatal(err)
			}
			if kind == "text" && (saved.Title != "Draft <title>" || saved.Description != "\nDraft <body>") ||
				kind == "planning" && (saved.Title != "Other editor" || saved.Status != "done" || saved.Priority != "high" || saved.PlannedStart != "2028-02-01") {
				t.Fatalf("reviewed draft was not preserved: %+v", saved)
			}
		})
	}
}

func TestEditDraftsSurviveSaveFailure(t *testing.T) {
	for _, kind := range []string{"text", "planning"} {
		t.Run(kind, func(t *testing.T) {
			web, _, client, root, logs := testServer(t)
			signIn(t, client, web.URL)
			item, revision, err := content.ReadPlanning(root, "first")
			if err != nil {
				t.Fatal(err)
			}
			_, page := request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
			values := url.Values{"csrf": {getCSRF(t, page)}, "id": {"first"}, "revision": {revision}}
			route, expected, operation := "/edit-text", `value="Retained title"`, "save item text"
			if kind == "text" {
				values.Set("title", "Retained title")
				values.Set("description", "Retained description")
			} else {
				route, expected, operation = "/edit-planning", `<option value="done" selected>`, "update item planning"
				values.Set("status", "done")
			}
			dir := filepath.Join(root, "features", "todo", "tasks", "first")
			restore := makeDirectoryReadOnly(t, dir)
			response, page := request(t, client, http.MethodPost, web.URL+route, values)
			if response.StatusCode != http.StatusInternalServerError || !strings.Contains(page, editDraftUnavailable) ||
				!strings.Contains(page, expected) || !strings.Contains(page, `name="revision" value="`+revision+`"`) ||
				strings.Contains(page, dir) || !strings.Contains(logs.String(), operation) {
				t.Fatalf("save failure lost draft or exposed internal details: %d %s", response.StatusCode, page)
			}
			unchanged, current, err := content.ReadPlanning(root, "first")
			if err != nil || current != revision || unchanged.Title != item.Title || unchanged.Status != item.Status {
				t.Fatalf("failed save changed the item: %+v %v", unchanged, err)
			}
			restore()
			response, _ = request(t, client, http.MethodPost, web.URL+route, values)
			if response.StatusCode != http.StatusSeeOther {
				t.Fatalf("draft could not be saved after resolving the error: %d", response.StatusCode)
			}
			saved, _, err := content.ReadPlanning(root, "first")
			if err != nil ||
				kind == "text" && (saved.Title != "Retained title" || saved.Description != "Retained description") ||
				kind == "planning" && saved.Status != "done" {
				t.Fatalf("retried draft was not saved: %+v %v", saved, err)
			}
		})
	}
}

func TestMissingItemRetainsEditDraft(t *testing.T) {
	web, _, client, _, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	for _, tc := range []struct {
		route, field, value, expected string
	}{
		{"/edit-text", "title", "Draft <title>", `value="Draft &lt;title&gt;"`},
		{"/edit-planning", "status", "done", `<option value="done" selected>`},
	} {
		response, page := request(t, client, http.MethodPost, web.URL+tc.route, url.Values{
			"csrf": {getCSRF(t, page)}, "id": {"missing"}, "revision": {"old"}, tc.field: {tc.value},
		})
		if response.StatusCode != http.StatusNotFound || !strings.Contains(page, editDraftMissing) || !strings.Contains(page, tc.expected) {
			t.Errorf("%s lost draft for missing item: %d %s", tc.route, response.StatusCode, page)
		}
	}
}

func TestEditTextThroughPreview(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	response, _ := request(t, client, http.MethodGet, web.URL+"/edit-text?id=first", nil)
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/login" {
		t.Fatalf("unauthenticated text edit: %d", response.StatusCode)
	}
	signIn(t, client, web.URL)
	response, page := request(t, client, http.MethodGet, web.URL+"/edit-text?id=first", nil)
	match := regexp.MustCompile(`name="revision" value="([^"]+)"`).FindStringSubmatch(page)
	if response.StatusCode != http.StatusOK || len(match) != 2 || !strings.Contains(page, "Task body") {
		t.Fatalf("edit form: %d %s", response.StatusCode, page)
	}
	values := url.Values{
		"id": {"first"}, "csrf": {"wrong"}, "revision": {match[1]},
		"title": {"Changed <script>title</script>"}, "description": {"Body <img src=x onerror=alert(1)>"},
	}
	response, _ = request(t, client, http.MethodPost, web.URL+"/edit-text", values)
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("missing CSRF accepted: %d", response.StatusCode)
	}
	values.Set("csrf", getCSRF(t, page))
	response, _ = request(t, client, http.MethodPost, web.URL+"/edit-text", values)
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/?id=first" {
		t.Fatalf("text save failed: %d", response.StatusCode)
	}
	project, err := content.LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	item := findDocument(&project, "first")
	if item.Title != values.Get("title") || item.Description != values.Get("description") {
		t.Fatalf("text not persisted: %+v", item)
	}
	_, page = request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	if !strings.Contains(page, "Changed &lt;script&gt;title&lt;/script&gt;") ||
		strings.Contains(page, "<script>title</script>") || strings.Contains(page, "<img src=x") {
		t.Fatal("edited text was not escaped")
	}
	response, page = request(t, client, http.MethodPost, web.URL+"/edit-text", values)
	if response.StatusCode != http.StatusConflict || !strings.Contains(page, "Save reviewed changes") ||
		strings.Contains(page, `<button type="submit">Save changes`) || !strings.Contains(page, "Body &lt;img") {
		t.Fatalf("stale text form did not preserve input: %d %s", response.StatusCode, page)
	}

}

func TestTextConflictResolutionRechecksLatestRevision(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/edit-text?id=first", nil)
	version := regexp.MustCompile(`name="revision" value="([^"]+)"`)
	original := version.FindStringSubmatch(page)[1]
	if err := content.UpdateText(root, "first", original, "Other editor title", "Other editor body"); err != nil {
		t.Fatal(err)
	}
	draft := url.Values{
		"id": {"first"}, "csrf": {getCSRF(t, page)}, "revision": {original},
		"title": {"My draft title"}, "description": {"\nMy unsaved body"},
	}
	response, page := request(t, client, http.MethodPost, web.URL+"/edit-text", draft)
	if response.StatusCode != http.StatusConflict || !strings.Contains(page, "Other editor body") ||
		!strings.Contains(page, "<textarea id=\"description\" name=\"description\" rows=\"10\">\n\nMy unsaved body") ||
		!strings.Contains(page, "Latest saved values") {
		t.Fatal("conflict did not show latest content beside retained draft")
	}
	reviewed := version.FindStringSubmatch(page)[1]
	if err := content.UpdateText(root, "first", reviewed, "Third title", "Another change during review"); err != nil {
		t.Fatal(err)
	}
	draft.Set("revision", reviewed)
	response, page = request(t, client, http.MethodPost, web.URL+"/edit-text", draft)
	if response.StatusCode != http.StatusConflict || !strings.Contains(page, "Another change during review") {
		t.Fatal("changes made during conflict review were overwritten")
	}
	draft.Set("revision", version.FindStringSubmatch(page)[1])
	draft.Set("description", "Merged body including both editors' changes")
	response, _ = request(t, client, http.MethodPost, web.URL+"/edit-text", draft)
	if response.StatusCode != http.StatusSeeOther {
		t.Fatal("reviewed conflict could not be saved")
	}
	item, _, err := content.ReadPlanning(root, "first")
	if err != nil || item.Description != draft.Get("description") || item.Title != draft.Get("title") {
		t.Fatal("reviewed result was not persisted")
	}
}

func TestEditTextInvalidInputAndPlanningConflict(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/edit-text?id=first", nil)
	version := regexp.MustCompile(`name="revision" value="([^"]+)"`).FindStringSubmatch(page)[1]
	values := url.Values{
		"id": {"first"}, "csrf": {getCSRF(t, page)}, "revision": {version},
		"title": {""}, "description": {"Keep my draft"},
	}
	response, result := request(t, client, http.MethodPost, web.URL+"/edit-text", values)
	if response.StatusCode != http.StatusBadRequest || !strings.Contains(result, "Keep my draft") || !strings.Contains(result, `role="alert"`) {
		t.Fatalf("invalid form not preserved: %d %s", response.StatusCode, result)
	}
	if err := content.UpdatePlanning(root, "first", version, content.PlanningFields{Status: "done"}); err != nil {
		t.Fatal(err)
	}
	values.Set("title", "A later edit")
	response, _ = request(t, client, http.MethodPost, web.URL+"/edit-text", values)
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("planning conflict ignored: %d", response.StatusCode)
	}
	response, _ = request(t, client, http.MethodGet, web.URL+"/edit-text?id=missing", nil)
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("missing item edit: %d", response.StatusCode)
	}
	values.Set("description", strings.Repeat("x", 3*content.MaxDescriptionBytes+(8<<10)))
	response, _ = request(t, client, http.MethodPost, web.URL+"/edit-text", values)
	if response.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized text form: %d", response.StatusCode)
	}
}
