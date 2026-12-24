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

func TestPostCommentOnOwner(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	body := "A note <script>alert(1)</script>\r\nSecond line."
	response, result := request(t, client, http.MethodPost, web.URL+"/comment", url.Values{
		"csrf": {getCSRF(t, page)}, "id": {"first"}, "body": {body}, "author": {"impersonated"},
	})
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("post comment: %d %s", response.StatusCode, result)
	}
	location, err := url.Parse(response.Header.Get("Location"))
	if err != nil || location.Query().Get("id") != "first" || location.Fragment == "" {
		t.Fatalf("comment redirect: %q %v", response.Header.Get("Location"), err)
	}
	project, err := content.LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	task := findDocument(&project, "first")
	if len(task.Children) != 1 || task.Children[0].Author != "preview" || task.Children[0].Description != "\n"+body+"\n" {
		t.Fatalf("incorrect comment saved: %+v", task.Children)
	}
	_, page = request(t, client, http.MethodGet, web.URL+location.RequestURI(), nil)
	if !strings.Contains(page, "&lt;script&gt;alert(1)&lt;/script&gt;") ||
		strings.Contains(page, "<script>alert(1)</script>") || !strings.Contains(page, `id="`+location.Fragment+`"`) {
		t.Fatalf("comment not safely displayed on owner: %s", page)
	}
	_, projectPage := request(t, client, http.MethodGet, web.URL+"/", nil)
	if strings.Contains(projectPage, "Second line.") {
		t.Fatal("comment displayed on a different owner")
	}
	response, _ = request(t, client, http.MethodGet, web.URL+"/?id="+location.Fragment, nil)
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("comment has independent page: %d", response.StatusCode)
	}
}

func TestPostCommentValidationAndAccess(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	response, _ := request(t, client, http.MethodPost, web.URL+"/comment", url.Values{"id": {"first"}, "body": {"Text"}})
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/login" {
		t.Fatalf("unauthenticated comment: %d", response.StatusCode)
	}
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	csrf := getCSRF(t, page)
	for _, tc := range []struct {
		name, token, owner, body string
		status                   int
	}{
		{"wrong token", "wrong", "first", "Text", http.StatusForbidden},
		{"missing owner", csrf, "missing", "Text", http.StatusNotFound},
		{"blank comment", csrf, "first", " \n\t", http.StatusBadRequest},
		{"too long", csrf, "first", strings.Repeat("<", content.MaxDescriptionBytes+1), http.StatusBadRequest},
		{"too large request", csrf, "first", strings.Repeat("x", 3*content.MaxDescriptionBytes+(8<<10)), http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response, result := request(t, client, http.MethodPost, web.URL+"/comment", url.Values{
				"csrf": {tc.token}, "id": {tc.owner}, "body": {tc.body},
			})
			if response.StatusCode != tc.status {
				t.Fatalf("got %d, want %d", response.StatusCode, tc.status)
			}
			if tc.status == http.StatusBadRequest && (!strings.Contains(result, `role="alert"`) ||
				!strings.Contains(result, `<textarea id="comment-body"`) || strings.Contains(result, strings.Repeat("<", 10))) {
				t.Fatal("invalid comment form not safely redisplayed")
			}
		})
	}
	response, _ = request(t, client, http.MethodGet, web.URL+"/comment", nil)
	if response.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET comment: %d", response.StatusCode)
	}
	project, err := content.LoadProject(root)
	if err != nil || len(findDocument(&project, "first").Children) != 0 {
		t.Fatalf("rejected comment changed project: %v", err)
	}
}

func TestCommentAndManualTimeDraftsSurviveStorageFailures(t *testing.T) {
	for _, kind := range []string{"comment", "time"} {
		for _, failure := range []string{"read", "write"} {
			t.Run(kind+"/"+failure, func(t *testing.T) {
				web, _, client, root, logs := testServer(t)
				signIn(t, client, web.URL)
				_, page := request(t, client, http.MethodGet, web.URL+"/?view=calendar&month=2028-02&id=first", nil)
				values := url.Values{
					"csrf": {getCSRF(t, page)}, "id": {"first"}, "view": {"calendar"}, "month": {"2028-02"},
				}
				route, expected, operation := "/comment", "<textarea id=\"draft-comment\" rows=\"8\" readonly>\n\nDraft &lt;comment&gt;", "save comment"
				if kind == "comment" {
					values.Set("body", "\nDraft <comment>")
				} else {
					route, expected, operation = "/time", "<textarea id=\"draft-notes\" rows=\"4\" readonly>\n\nDraft &lt;notes&gt;", "save tracked time"
					values.Set("action", "manual")
					values.Set("started", "2020-01-02T10:00")
					values.Set("finished", "2020-01-02T11:00")
					values.Set("notes", "\nDraft <notes>")
				}
				var restore func()
				if failure == "read" {
					stage := filepath.Join(root, ".fir-edit-private")
					if err := os.WriteFile(stage, []byte("unpublished"), 0o600); err != nil {
						t.Fatal(err)
					}
					preserved := filepath.Join(t.TempDir(), "preserved")
					restore = func() {
						if err := os.Rename(stage, preserved); err != nil {
							t.Fatal(err)
						}
					}
				} else {
					restore = makeDirectoryReadOnly(t, filepath.Join(root, "features", "todo", "tasks", "first"))
				}
				response, page := request(t, client, http.MethodPost, web.URL+route, values)
				if response.StatusCode != http.StatusInternalServerError || !strings.Contains(page, expected) ||
					!strings.Contains(page, "Check the item before retrying to avoid duplicate records.") ||
					!strings.Contains(page, `href="/?view=calendar&amp;month=2028-02&amp;id=first"`) ||
					strings.Contains(page, "<form") || strings.Contains(page, root) || !strings.Contains(logs.String(), operation) {
					t.Fatalf("failed %s did not preserve draft safely: %d %s", kind, response.StatusCode, page)
				}
				if failure == "read" && (!strings.Contains(page, writeRecoveryNotice) || strings.Contains(page, ".fir-edit-private")) {
					t.Fatalf("recovery notice missing or exposed internal details: %s", page)
				}
				if kind == "time" && (!strings.Contains(page, `value="2020-01-02T10:00"`) || !strings.Contains(page, `value="2020-01-02T11:00"`)) {
					t.Fatal("manual time timestamps were not retained")
				}
				if failure == "read" {
					web.Close()
				}
				restore()
				if failure == "read" {
					web, _, client, _, _ = testServerAt(t, root)
					signIn(t, client, web.URL)
					_, page := request(t, client, http.MethodGet, web.URL+"/?view=calendar&month=2028-02&id=first", nil)
					values.Set("csrf", getCSRF(t, page))
				}
				response, _ = request(t, client, http.MethodPost, web.URL+route, values)
				if response.StatusCode != http.StatusSeeOther {
					t.Fatalf("draft could not be submitted after recovery: %d", response.StatusCode)
				}
				project, err := content.LoadProject(root)
				if err != nil {
					t.Fatal(err)
				}
				item := findDocument(&project, "first")
				if kind == "comment" && (len(item.Children) != 1 || !strings.Contains(item.Children[0].Description, "Draft <comment>")) ||
					kind == "time" && (len(item.TimeEntries) != 1 || item.TimeEntries[0].Notes != "\nDraft <notes>") {
					t.Fatalf("recovered draft changed or was duplicated: %+v", item)
				}
			})
		}
	}
}

func TestDraftSurvivesInvalidInputAndUnavailableProject(t *testing.T) {
	for _, kind := range []string{"comment", "time"} {
		t.Run(kind, func(t *testing.T) {
			web, _, client, root, _ := testServer(t)
			signIn(t, client, web.URL)
			_, page := request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
			values := url.Values{"csrf": {getCSRF(t, page)}, "id": {"first"}}
			route, expected := "/comment", "<textarea id=\"draft-comment\" rows=\"8\" readonly>\n\n </textarea>"
			if kind == "comment" {
				values.Set("body", "\n ")
			} else {
				route, expected = "/time", `value="invalid"`
				values.Set("action", "manual")
				values.Set("started", "invalid")
				values.Set("notes", "Keep notes")
			}
			stage := filepath.Join(root, ".fir-edit-private")
			if err := os.WriteFile(stage, []byte("unpublished"), 0o600); err != nil {
				t.Fatal(err)
			}
			response, page := request(t, client, http.MethodPost, web.URL+route, values)
			if response.StatusCode != http.StatusInternalServerError || !strings.Contains(page, expected) ||
				strings.Contains(page, filepath.Base(stage)) || !strings.Contains(page, writeRecoveryNotice) || !strings.Contains(page, "Copy this draft somewhere safe.") {
				t.Fatalf("invalid draft was lost when project could not be read: %d %s", response.StatusCode, page)
			}
		})
	}
}

func TestCommentAndTimeDraftsSurviveMissingOwner(t *testing.T) {
	web, _, client, _, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	csrf := getCSRF(t, page)
	for _, tc := range []struct {
		name, route, expected string
		fields                url.Values
	}{
		{"valid comment", "/comment", "Draft &lt;comment&gt;", url.Values{"body": {"Draft <comment>"}}},
		{"invalid comment", "/comment", "<textarea id=\"draft-comment\" rows=\"8\" readonly>\n\n </textarea>", url.Values{"body": {"\n "}}},
		{"manual time", "/time", "Draft &lt;notes&gt;", url.Values{
			"action": {"manual"}, "started": {"2020-01-02T10:00"}, "finished": {"2020-01-02T11:00"}, "notes": {"Draft <notes>"},
		}},
		{"invalid manual time", "/time", `value="invalid"`, url.Values{"action": {"manual"}, "started": {"invalid"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.fields.Set("csrf", csrf)
			tc.fields.Set("id", "missing")
			response, page := request(t, client, http.MethodPost, web.URL+tc.route, tc.fields)
			if response.StatusCode != http.StatusNotFound || !strings.Contains(page, tc.expected) ||
				!strings.Contains(page, "The item was not found.") || strings.Contains(page, "<form") {
				t.Fatalf("missing owner lost draft: %d %s", response.StatusCode, page)
			}
		})
	}
}

func TestInvalidCommentRetainsLeadingNewline(t *testing.T) {
	web, _, client, _, _ := testServer(t)
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	response, page := request(t, client, http.MethodPost, web.URL+"/comment", url.Values{
		"csrf": {getCSRF(t, page)}, "id": {"first"}, "body": {"\n "},
	})
	if response.StatusCode != http.StatusBadRequest || !strings.Contains(page, "aria-invalid=\"true\">\n\n </textarea>") {
		t.Fatal("invalid comment lost its leading newline")
	}
}
