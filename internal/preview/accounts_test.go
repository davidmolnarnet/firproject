package preview

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/davidmolnarnet/firproject/internal/content"
	"github.com/davidmolnarnet/firproject/internal/identity"
)

var accountCredentials = sync.OnceValues(func() ([2]string, error) {
	password, hash, err := identity.GeneratePassword()
	return [2]string{password, hash}, err
})

func saveAccounts(t *testing.T, path string, config identity.Config) {
	t.Helper()
	data, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func accountServer(t *testing.T, ctx context.Context, configure func(*identity.Config)) (*httptest.Server, *Server, *http.Client, string, string, identity.Config, string) {
	t.Helper()
	legacy, _, _, root, _ := testServer(t)
	legacy.Close()
	pair, err := accountCredentials()
	if err != nil {
		t.Fatal(err)
	}
	config := identity.Config{
		ProjectDirectory: root,
		Users: []identity.User{
			{ID: "test-editor", Role: "editor", PasswordHash: pair[1]},
			{ID: "test-viewer", Role: "viewer", PasswordHash: pair[1]},
		},
	}
	if configure != nil {
		configure(&config)
	}
	path := filepath.Join(t.TempDir(), "accounts.json")
	saveAccounts(t, path, config)
	web := httptest.NewUnstartedServer(nil)
	var logs bytes.Buffer
	server, err := NewWithAccounts(ctx, root, web.Listener.Addr().String(), path, log.New(&logs, "", 0))
	if err != nil {
		web.Close()
		t.Fatal(err)
	}
	web.Config.Handler = server
	web.Start()
	t.Cleanup(web.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := web.Client()
	client.Jar = jar
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return web, server, client, root, path, config, pair[0]
}

func accountSignIn(t *testing.T, client *http.Client, base, user, password string) {
	t.Helper()
	_, page := request(t, client, http.MethodGet, base+"/login", nil)
	response, body := request(t, client, http.MethodPost, base+"/login", url.Values{
		"csrf": {getCSRF(t, page)}, "username": {user}, "password": {password},
	})
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/" {
		t.Fatalf("account login failed: %d %s", response.StatusCode, body)
	}
}

func TestAccountServerUsesActualConfigurationPath(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project")
	if err := content.InitProject(root, "project", "Project"); err != nil {
		t.Fatal(err)
	}
	pair, err := accountCredentials()
	if err != nil {
		t.Fatal(err)
	}
	parent, other := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(other, "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(parent, "link")
	if err := os.Symlink(filepath.Join(other, "child"), link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	config := identity.Config{
		ProjectDirectory: root,
		Users:            []identity.User{{ID: "wrong-editor", Role: "editor", PasswordHash: pair[1]}},
	}
	saveAccounts(t, filepath.Join(parent, "accounts.json"), config)
	config.Users[0].ID = "actual-editor"
	actual := filepath.Join(other, "accounts.json")
	saveAccounts(t, actual, config)
	path := link + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "accounts.json"
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	relativeParent, err := filepath.Rel(cwd, parent)
	if err != nil {
		t.Fatal(err)
	}
	relative := filepath.Join(relativeParent, "link") + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "accounts.json"
	for name, configPath := range map[string]string{"absolute": path, "relative": relative} {
		t.Run(name, func(t *testing.T) {
			config.Users[0].ID = "actual-editor"
			saveAccounts(t, actual, config)
			server, err := NewWithAccounts(context.Background(), root, "127.0.0.1:8080", configPath, log.New(&bytes.Buffer{}, "", 0))
			if err != nil {
				t.Fatal(err)
			}
			if server.accounts.Users[0].ID != "actual-editor" {
				t.Fatalf("server loaded wrong account: %q", server.accounts.Users[0].ID)
			}
			config.Users[0].ID = "updated-editor"
			saveAccounts(t, actual, config)
			reloaded, err := identity.Load(server.accountPath, root)
			if err != nil || reloaded.Users[0].ID != "updated-editor" {
				t.Fatalf("server would reload wrong account: %+v, %v", reloaded, err)
			}
		})
	}
}

func TestAccountRolesAndCommentIdentity(t *testing.T) {
	web, _, client, root, _, _, password := accountServer(t, context.Background(), nil)
	_, login := request(t, client, http.MethodGet, web.URL+"/login", nil)
	if !strings.Contains(login, `autocomplete="username"`) || strings.Contains(login, `name="code"`) {
		t.Fatal("account mode did not replace shared-code sign-in")
	}
	response, body := request(t, client, http.MethodPost, web.URL+"/login", url.Values{
		"csrf": {getCSRF(t, login)}, "code": {testCode},
	})
	if response.StatusCode != http.StatusOK || !strings.Contains(body, "Incorrect username or password") {
		t.Fatal("shared-code login remained available")
	}
	accountSignIn(t, client, web.URL, "test-editor", password)
	response, page := request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(page, "Edit item") || !strings.Contains(page, "Posted as test-editor.") {
		t.Fatalf("editor controls missing: %d", response.StatusCode)
	}
	response, body = request(t, client, http.MethodPost, web.URL+"/comment", url.Values{
		"csrf": {getCSRF(t, page)}, "id": {"first"}, "body": {"Account comment"}, "author": {"forged-author"},
	})
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("comment failed: %d %s", response.StatusCode, body)
	}
	project, err := content.LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	task := findDocument(&project, "first")
	if len(task.Children) != 1 || task.Children[0].Author != "test-editor" {
		t.Fatal("comment did not use authenticated identity")
	}
	accountSignIn(t, client, web.URL, "test-viewer", password)
	_, page = request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	for _, editing := range []string{`href="/new?`, `href="/edit-`, `action="/edit-text"`, `action="/edit-planning"`, `action="/upload"`, `action="/comment"`, "Posted as"} {
		if strings.Contains(page, editing) {
			t.Fatalf("viewer was offered editing control %q", editing)
		}
	}
	csrf := getCSRF(t, page)
	for _, route := range []string{"/new", "/edit-text", "/edit-planning", "/move-status", "/upload", "/comment"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			response, _ := request(t, client, method, web.URL+route, url.Values{
				"csrf": {csrf}, "id": {"first"}, "body": {"Not allowed"}, "status": {"done"},
			})
			if response.StatusCode != http.StatusForbidden {
				t.Errorf("viewer %s %s: %d", method, route, response.StatusCode)
			}
		}
	}
	_, board := request(t, client, http.MethodGet, web.URL+"/?view=board", nil)
	if strings.Contains(board, `draggable="true"`) || strings.Contains(board, `action="/move-status"`) {
		t.Fatal("viewer board offered status changes")
	}
	response, board = request(t, client, http.MethodGet, web.URL+"/?view=board&id=first", nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(board, "Task body") ||
		strings.Contains(board, `href="/edit-`) || strings.Contains(board, `action="/edit-text"`) ||
		strings.Contains(board, `action="/edit-planning"`) || strings.Contains(board, `action="/comment"`) {
		t.Fatal("viewer board selection did not preserve read-only access")
	}
	response, _ = request(t, client, http.MethodPost, web.URL+"/theme", url.Values{"csrf": {csrf}, "theme": {"dark"}})
	if response.StatusCode != http.StatusSeeOther {
		t.Fatal("viewer could not change personal theme")
	}
	response, _ = request(t, client, http.MethodPost, web.URL+"/logout", url.Values{"csrf": {csrf}})
	if response.StatusCode != http.StatusSeeOther {
		t.Fatal("viewer could not sign out")
	}
}

func TestAccountConfigurationRevokesSessionsAndFailsClosed(t *testing.T) {
	web, _, client, _, path, config, password := accountServer(t, context.Background(), nil)
	accountSignIn(t, client, web.URL, "test-editor", password)
	config.Users[0].Role = "viewer"
	saveAccounts(t, path, config)
	response, _ := request(t, client, http.MethodGet, web.URL+"/", nil)
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/login" {
		t.Fatal("existing session survived role change")
	}
	accountSignIn(t, client, web.URL, "test-editor", password)
	response, _ = request(t, client, http.MethodPost, web.URL+"/comment", nil)
	if response.StatusCode != http.StatusForbidden {
		t.Fatal("new session retained prior privileges")
	}
	config.Users[0].Disabled = true
	saveAccounts(t, path, config)
	response, _ = request(t, client, http.MethodGet, web.URL+"/", nil)
	if response.StatusCode != http.StatusSeeOther {
		t.Fatal("disabled session survived")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	response, page := request(t, client, http.MethodGet, web.URL+"/login", nil)
	if response.StatusCode != http.StatusServiceUnavailable || strings.Contains(page, "Access code") {
		t.Fatal("missing account configuration did not fail closed")
	}
}

func TestAccountLoginCSRFAndSessionRotation(t *testing.T) {
	web, server, client, _, _, _, password := accountServer(t, context.Background(), nil)
	response, _ := request(t, client, http.MethodPost, web.URL+"/login", url.Values{
		"username": {"test-editor"}, "password": {password},
	})
	if response.StatusCode != http.StatusForbidden {
		t.Fatal("account login accepted missing CSRF")
	}
	accountSignIn(t, client, web.URL, "test-editor", password)
	server.mu.Lock()
	count := len(server.sessions)
	server.mu.Unlock()
	if count != 1 {
		t.Fatal("missing initial session")
	}
	accountSignIn(t, client, web.URL, "test-viewer", password)
	server.mu.Lock()
	defer server.mu.Unlock()
	if len(server.sessions) != 1 {
		t.Fatal("prior session was not invalidated when signing in again")
	}
	for _, current := range server.sessions {
		if current.userID != "test-viewer" || current.role != "viewer" {
			t.Fatal("rotated session has wrong identity")
		}
	}
}
