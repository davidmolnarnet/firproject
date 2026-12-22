package preview

import (
	"net/http"
	"net/url"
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
