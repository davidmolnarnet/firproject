package preview

import (
	"bytes"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/davidmolnarnet/firproject/internal/content"
)

const testCode = "a-long-random-looking-test-code-1234567890"

var csrfPattern = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

func TestContentErrorsNeedingRecoveryAreNotUserErrors(t *testing.T) {
	for _, target := range []error{content.ErrConflict, content.ErrInvalidItem, content.ErrItemNotFound, content.ErrAttachmentTooLarge} {
		if !isSafeContentError(target, target) {
			t.Errorf("ordinary error %v was not recognized", target)
		}
		combined := errors.Join(target, content.ErrWriteRecoveryRequired)
		if isSafeContentError(combined, target) {
			t.Errorf("recovery-required error %v was treated as an ordinary user error", target)
		}
		if got := contentErrorNotice(combined, "ordinary error"); got != writeRecoveryNotice {
			t.Errorf("recovery-required error %v got notice %q", target, got)
		}
	}
	if got := contentErrorNotice(content.ErrConflict, "ordinary error"); got != "ordinary error" {
		t.Errorf("ordinary error got notice %q", got)
	}
	if got := contentErrorNotice(errWritesPaused, "ordinary error"); got != writesPausedNotice {
		t.Errorf("paused write got notice %q", got)
	}
}

func TestInterruptedProjectShowsRecoveryNotice(t *testing.T) {
	web, _, client, root, logs := testServer(t)
	signIn(t, client, web.URL)
	stage := filepath.Join(root, ".fir-edit-private")
	if err := os.WriteFile(stage, []byte("unpublished"), 0o600); err != nil {
		t.Fatal(err)
	}
	response, page := request(t, client, http.MethodGet, web.URL+"/", nil)
	if response.StatusCode != http.StatusInternalServerError || !strings.Contains(page, writeRecoveryNotice) ||
		strings.Contains(page, filepath.Base(stage)) || !strings.Contains(logs.String(), stage) {
		t.Fatalf("recovery notice missing or exposed private details: %d %s", response.StatusCode, page)
	}
}

func TestWriteRecoveryBlocksFurtherMutations(t *testing.T) {
	web, server, client, root, _ := testServer(t)
	signIn(t, client, web.URL)
	if server.WriteRecoveryRequired() {
		t.Fatal("new preview unexpectedly requires write recovery")
	}
	_, page := request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	csrf := getCSRF(t, page)
	_, revision, err := content.ReadPlanning(root, "first")
	if err != nil {
		t.Fatal(err)
	}
	server.contentMu.Lock()
	err = server.writeContentLocked(func() error { return errors.Join(content.ErrConflict, content.ErrWriteRecoveryRequired) })
	called := false
	blockedErr := server.writeContentLocked(func() error {
		called = true
		return nil
	})
	server.contentMu.Unlock()
	if !errors.Is(err, content.ErrWriteRecoveryRequired) || !errors.Is(blockedErr, content.ErrWriteRecoveryRequired) || called || !server.WriteRecoveryRequired() {
		t.Fatalf("recovery state did not block writes: %v, %v, called %t", err, blockedErr, called)
	}

	for _, tc := range []struct {
		route, draft string
		values       url.Values
	}{
		{"/new", `value="Retained task"`, url.Values{"parent": {"first"}, "kind": {"task"}, "title": {"Retained task"}}},
		{"/edit-text", `value="Retained title"`, url.Values{"id": {"first"}, "revision": {revision}, "title": {"Retained title"}, "description": {"Retained body"}}},
		{"/edit-planning", `<option value="high" selected>`, url.Values{"id": {"first"}, "revision": {revision}, "priority": {"high"}}},
		{"/comment", "Retained comment", url.Values{"id": {"first"}, "body": {"Retained comment"}}},
		{"/time", "Retained notes", url.Values{"id": {"first"}, "action": {"manual"}, "started": {"2020-01-02T10:00"}, "finished": {"2020-01-02T11:00"}, "notes": {"Retained notes"}}},
		{"/time", "Invalid draft notes", url.Values{"id": {"first"}, "action": {"manual"}, "started": {"invalid"}, "notes": {"Invalid draft notes"}}},
		{"/move-status", "", url.Values{"id": {"first"}, "revision": {revision}, "status": {"done"}}},
	} {
		t.Run(tc.route, func(t *testing.T) {
			tc.values.Set("csrf", csrf)
			response, page := request(t, client, http.MethodPost, web.URL+tc.route, tc.values)
			if response.StatusCode != http.StatusInternalServerError || !strings.Contains(page, writesPausedNotice) ||
				tc.draft != "" && !strings.Contains(page, tc.draft) {
				t.Fatalf("blocked write did not retain the draft or show recovery: %d %s", response.StatusCode, page)
			}
		})
	}
	response, page := uploadRequest(t, client, web.URL, csrf, "first", "file.txt", strings.NewReader("attachment"))
	if response.StatusCode != http.StatusInternalServerError || !strings.Contains(page, writesPausedNotice) {
		t.Fatalf("attachment upload was not blocked: %d %s", response.StatusCode, page)
	}
	response, page = request(t, client, http.MethodGet, web.URL+"/?view=board&id=first", nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(page, "Project writes are paused.") ||
		!strings.Contains(page, "Changes are paused until the project has been inspected.") ||
		strings.Contains(page, "Your viewer role provides read-only access.") ||
		strings.Contains(page, `draggable="true"`) || strings.Contains(page, `action="/move-status"`) ||
		strings.Contains(page, `href="/edit-text`) {
		t.Fatalf("recovery state was not shown as read-only: %d %s", response.StatusCode, page)
	}
	project, err := content.LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	item := findDocument(&project, "first")
	if item == nil || item.Title != "First task" || item.Status != "" || item.Priority != "" || len(item.Children) != 0 || len(item.TimeEntries) != 0 {
		t.Fatalf("blocked mutations changed the project: %+v", item)
	}
}

func TestOrdinaryWriteFailureDoesNotBlockMutations(t *testing.T) {
	server := &Server{}
	server.contentMu.Lock()
	defer server.contentMu.Unlock()
	if err := server.writeContentLocked(func() error { return content.ErrConflict }); !errors.Is(err, content.ErrConflict) {
		t.Fatalf("ordinary conflict changed: %v", err)
	}
	if err := server.writeContentLocked(func() error { return nil }); err != nil {
		t.Fatalf("ordinary conflict blocked subsequent write: %v", err)
	}
}

func testServer(t *testing.T) (*httptest.Server, *Server, *http.Client, string, *bytes.Buffer) {
	t.Helper()
	root := t.TempDir()
	data := "---\ntype: project\nid: project\ntitle: \"<img src=x onerror=alert(1)>\"\n---\n\nHello <script>bad</script>\n"
	if err := os.WriteFile(filepath.Join(root, "project.md"), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	task := filepath.Join(root, "features", "todo", "tasks", "first")
	if err := os.MkdirAll(task, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "features", "todo", "feature.md"), []byte("---\ntype: feature\nid: todo\ntitle: To do\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(task, "task.md"), []byte("---\ntype: task\nid: first\ntitle: First task\n---\n\nTask body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return testServerAt(t, root)
}

func testServerAt(t *testing.T, root string) (*httptest.Server, *Server, *http.Client, string, *bytes.Buffer) {
	t.Helper()
	web := httptest.NewUnstartedServer(nil)
	var logs bytes.Buffer
	handler, err := New(root, web.Listener.Addr().String(), testCode, log.New(&logs, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	web.Config.Handler = handler
	web.Start()
	t.Cleanup(web.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := web.Client()
	client.Jar = jar
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return web, handler, client, root, &logs
}

func makeDirectoryReadOnly(t *testing.T, dir string) func() {
	t.Helper()
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	restore := func() {
		if err := os.Chmod(dir, info.Mode().Perm()); err != nil {
			t.Errorf("restore directory permissions: %v", err)
		}
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restore)
	probe := filepath.Join(dir, "permission-probe")
	if err := os.WriteFile(probe, nil, 0o600); err == nil {
		if err := os.Remove(probe); err != nil {
			t.Fatal(err)
		}
		t.Skip("filesystem or user does not enforce directory write permissions")
	} else if !os.IsPermission(err) {
		t.Fatalf("probe directory permissions: %v", err)
	}
	return restore
}

func request(t *testing.T, client *http.Client, method, url string, data url.Values) (*http.Response, string) {
	t.Helper()
	var body io.Reader
	if data != nil {
		body = strings.NewReader(data.Encode())
	}
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	if data != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	content, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response, string(content)
}

func getCSRF(t *testing.T, body string) string {
	t.Helper()
	match := csrfPattern.FindStringSubmatch(body)
	if len(match) != 2 {
		t.Fatalf("missing CSRF token in page: %s", body)
	}
	return match[1]
}

func signIn(t *testing.T, client *http.Client, base string) {
	t.Helper()
	response, body := request(t, client, http.MethodGet, base+"/login", nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("login page: status %d: %s", response.StatusCode, body)
	}
	response, body = request(t, client, http.MethodPost, base+"/login", url.Values{
		"csrf": {getCSRF(t, body)}, "code": {testCode},
	})
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/" {
		t.Fatalf("login: status %d, body %s", response.StatusCode, body)
	}
}

func TestPreviewAuthenticationAndBrowsing(t *testing.T) {
	web, _, client, _, _ := testServer(t)
	response, _ := request(t, client, http.MethodGet, web.URL+"/", nil)
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/login" {
		t.Fatalf("unauthenticated status %d", response.StatusCode)
	}
	signIn(t, client, web.URL)
	response, body := request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(body, "First task") || !strings.Contains(body, "Task body") {
		t.Fatalf("task page: status %d, body %s", response.StatusCode, body)
	}
	if strings.Contains(body, "<img src=x") || strings.Contains(body, "<script>bad</script>") ||
		!strings.Contains(body, "&lt;img") {
		t.Fatalf("project content was not escaped: %s", body)
	}
	if response.Header.Get("Content-Security-Policy") == "" || response.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("missing security headers: %v", response.Header)
	}
	response, _ = request(t, client, http.MethodGet, web.URL+"/?id=missing", nil)
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("missing item status %d", response.StatusCode)
	}
}

func TestLoginAndLogoutCSRF(t *testing.T) {
	web, _, client, _, _ := testServer(t)
	response, _ := request(t, client, http.MethodPost, web.URL+"/login", url.Values{"code": {testCode}, "csrf": {"bad"}})
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("login without token: %d", response.StatusCode)
	}
	signIn(t, client, web.URL)
	response, _ = request(t, client, http.MethodPost, web.URL+"/logout", url.Values{"csrf": {"bad"}})
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("logout without token: %d", response.StatusCode)
	}
	_, body := request(t, client, http.MethodGet, web.URL+"/", nil)
	response, _ = request(t, client, http.MethodPost, web.URL+"/logout", url.Values{"csrf": {getCSRF(t, body)}})
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("logout status %d", response.StatusCode)
	}
	response, _ = request(t, client, http.MethodGet, web.URL+"/", nil)
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/login" {
		t.Fatalf("session remains authenticated: %d", response.StatusCode)
	}
}

func TestExpiredSessionAndInvalidHost(t *testing.T) {
	web, server, client, _, _ := testServer(t)
	signIn(t, client, web.URL)
	address, err := url.Parse(web.URL)
	if err != nil {
		t.Fatal(err)
	}
	for _, cookie := range client.Jar.Cookies(address) {
		if cookie.Name == server.sessionName {
			server.mu.Lock()
			current := server.sessions[cookie.Value]
			current.expires = time.Now().Add(-time.Second)
			server.sessions[cookie.Value] = current
			server.mu.Unlock()
		}
	}
	response, _ := request(t, client, http.MethodGet, web.URL+"/", nil)
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("expired session status %d", response.StatusCode)
	}
	req, err := http.NewRequest(http.MethodGet, web.URL+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "attacker.example"
	response, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid host status %d", response.StatusCode)
	}
}

func TestPreviewReloadsAndReportsInvalidContent(t *testing.T) {
	web, _, client, root, logs := testServer(t)
	signIn(t, client, web.URL)
	path := filepath.Join(root, "project.md")
	if err := os.WriteFile(path, []byte("---\ntype: project\nid: project\ntitle: Updated\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	response, body := request(t, client, http.MethodGet, web.URL+"/", nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(body, "Updated") {
		t.Fatalf("updated project: %d %s", response.StatusCode, body)
	}
	if err := os.WriteFile(path, []byte("invalid"), 0o644); err != nil {
		t.Fatal(err)
	}
	response, body = request(t, client, http.MethodGet, web.URL+"/", nil)
	if response.StatusCode != http.StatusInternalServerError || strings.Contains(body, root) || !strings.Contains(logs.String(), "load project") {
		t.Fatalf("invalid project: %d %s, logs %s", response.StatusCode, body, logs.String())
	}
}

func TestRejectNonLoopbackHost(t *testing.T) {
	_, err := New(".", "0.0.0.0:8080", testCode, log.New(io.Discard, "", 0))
	if err == nil {
		t.Fatal("expected non-loopback host to be rejected")
	}
}

func TestPreviewSessionsDoNotConflictAcrossPorts(t *testing.T) {
	first, _, firstClient, _, _ := testServer(t)
	second, _, secondClient, _, _ := testServer(t)
	secondClient.Jar = firstClient.Jar
	signIn(t, firstClient, first.URL)
	signIn(t, secondClient, second.URL)
	response, _ := request(t, firstClient, http.MethodGet, first.URL+"/", nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("first preview session was lost: %d", response.StatusCode)
	}
	response, _ = request(t, secondClient, http.MethodGet, second.URL+"/", nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("second preview session was lost: %d", response.StatusCode)
	}
}

func TestLoginAttemptsAreLimited(t *testing.T) {
	web, _, client, _, _ := testServer(t)
	for i := 0; i < 10; i++ {
		_, body := request(t, client, http.MethodGet, web.URL+"/login", nil)
		response, body := request(t, client, http.MethodPost, web.URL+"/login", url.Values{
			"csrf": {getCSRF(t, body)}, "code": {"incorrect"},
		})
		if response.StatusCode != http.StatusOK || !strings.Contains(body, "Incorrect access code") {
			t.Fatalf("attempt %d: status %d", i+1, response.StatusCode)
		}
	}
	_, body := request(t, client, http.MethodGet, web.URL+"/login", nil)
	response, _ := request(t, client, http.MethodPost, web.URL+"/login", url.Values{
		"csrf": {getCSRF(t, body)}, "code": {testCode},
	})
	if response.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected rate limit, got %d", response.StatusCode)
	}
}
