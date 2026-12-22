package preview

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/davidmolnarnet/firproject/internal/content"
)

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
		"title": {"My draft title"}, "description": {"My unsaved body"},
	}
	response, page := request(t, client, http.MethodPost, web.URL+"/edit-text", draft)
	if response.StatusCode != http.StatusConflict || !strings.Contains(page, "Other editor body") ||
		!strings.Contains(page, "My unsaved body") || !strings.Contains(page, "Latest saved values") {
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
