package preview

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/davidmolnarnet/firproject/internal/backup"
)

func awaitBackup(t *testing.T, server *Server, failed bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		view := server.backupView()
		if failed && view.Failed || !failed && !view.Pending && view.LastSave != "" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("backup did not reach expected state: %+v", server.backupView())
}

func TestAutomaticBackupCoalescesAndFlushes(t *testing.T) {
	web, server, client, _, _ := testServer(t)
	repo := filepath.Join(t.TempDir(), "backup")
	if err := backup.Init(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	stop, err := server.EnableBackup(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	signIn(t, client, web.URL)
	for _, title := range []string{"First edit", "Second edit", "Latest edit"} {
		_, page := request(t, client, http.MethodGet, web.URL+"/edit-text?id=first", nil)
		version := regexp.MustCompile(`name="revision" value="([^"]+)"`).FindStringSubmatch(page)[1]
		response, _ := request(t, client, http.MethodPost, web.URL+"/edit-text", url.Values{
			"csrf": {getCSRF(t, page)}, "id": {"first"}, "revision": {version}, "title": {title},
		})
		if response.StatusCode != http.StatusSeeOther {
			t.Fatal("edit failed")
		}
	}
	awaitBackup(t, server, false)
	count := func() string {
		t.Helper()
		output, err := exec.Command("git", "-C", repo, "rev-list", "--count", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(output))
	}
	if count() != "1" {
		t.Fatal("rapid edits were not coalesced")
	}
	_, page := request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	response, _ := request(t, client, http.MethodPost, web.URL+"/comment", url.Values{
		"csrf": {getCSRF(t, page)}, "id": {"first"}, "body": {"Final edit before shutdown"},
	})
	if response.StatusCode != http.StatusSeeOther || !server.backupView().Pending {
		t.Fatal("successful mutation did not queue a backup")
	}
	stop()
	if count() != "2" {
		t.Fatal("shutdown did not flush pending changes")
	}
}

func TestAutomaticBackupFailureIsVisible(t *testing.T) {
	web, server, client, _, logs := testServer(t)
	repo := filepath.Join(t.TempDir(), "backup")
	if err := backup.Init(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	stop, err := server.EnableBackup(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if err := os.WriteFile(filepath.Join(repo, "fir-backup.json"), []byte("Invalid marker"), 0o600); err != nil {
		t.Fatal(err)
	}
	awaitBackup(t, server, true)
	signIn(t, client, web.URL)
	response, page := request(t, client, http.MethodGet, web.URL+"/", nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(page, "Git backup needs attention.") ||
		strings.Contains(page, repo) {
		t.Fatal("backup failure was hidden or exposed private paths")
	}
	stop()
	if !strings.Contains(logs.String(), "automatic Git backup") {
		t.Fatal("backup error was not logged")
	}
}
