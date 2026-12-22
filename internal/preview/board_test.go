package preview

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/davidmolnarnet/firproject/internal/content"
)

func TestBoardRejectsStaleMoves(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/?view=board", nil)
	match := regexp.MustCompile(`name="revision" value="([^"]+)"`).FindStringSubmatch(page)
	if len(match) != 2 {
		t.Fatal("board revision missing")
	}
	if err := content.UpdateText(root, "first", match[1], "Updated task", "Updated description"); err != nil {
		t.Fatal(err)
	}
	response, _ := request(t, client, http.MethodPost, web.URL+"/move-status", url.Values{
		"id": {"first"}, "csrf": {getCSRF(t, page)}, "status": {"done"}, "revision": {match[1]},
	})
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("stale board move accepted: %d", response.StatusCode)
	}
	project, err := content.LoadProject(root)
	if err != nil || findDocument(&project, "first").Status != "" {
		t.Fatalf("stale move changed status: %v", err)
	}
	response, _ = request(t, client, http.MethodPost, web.URL+"/move-status", url.Values{
		"id": {"project"}, "csrf": {getCSRF(t, page)}, "status": {"done"}, "revision": {project.Revision},
	})
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("non-task board move accepted: %d", response.StatusCode)
	}
}

func TestBoardProvidesEmptyWorkflowColumns(t *testing.T) {
	web, _, client, _, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/?view=board", nil)
	for _, status := range []string{"open", "in-progress", "done"} {
		if !strings.Contains(page, `data-status="`+status+`"`) {
			t.Errorf("empty destination column missing: %s", status)
		}
	}
}
