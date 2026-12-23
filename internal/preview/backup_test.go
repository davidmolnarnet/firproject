package preview

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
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
	if err := stop(); err != nil {
		t.Fatalf("final backup failed: %v", err)
	}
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
		strings.Contains(page, repo) || strings.Contains(page, "A previous backup needs review.") {
		t.Fatal("backup failure was hidden or exposed private paths")
	}
	if err := stop(); err == nil {
		t.Fatal("final backup failure was not returned")
	}
	if err := stop(); err == nil {
		t.Fatal("repeated stop lost the final backup failure")
	}
	if !strings.Contains(logs.String(), "automatic Git backup") {
		t.Fatal("backup error was not logged")
	}
}

func TestInterruptedBackupIsVisibleAndPreserved(t *testing.T) {
	web, server, client, _, logs := testServer(t)
	repo := filepath.Join(t.TempDir(), "backup")
	if err := backup.Init(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(repo, ".git", "fir-stage-private-recovery-name")
	if err := os.WriteFile(stage, []byte("recovery data"), 0o600); err != nil {
		t.Fatal(err)
	}
	stop, err := server.EnableBackup(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	awaitBackup(t, server, true)
	signIn(t, client, web.URL)
	response, page := request(t, client, http.MethodGet, web.URL+"/", nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(page, "Git backup needs attention.") ||
		!strings.Contains(page, "A previous backup needs review.") ||
		!strings.Contains(page, "do not reset or delete them before inspection.") ||
		strings.Contains(page, repo) || strings.Contains(page, "fir-stage-private-recovery-name") {
		t.Fatal("interrupted backup was hidden or exposed private paths")
	}
	if err := stop(); !errors.Is(err, backup.ErrInterruptedBackup) {
		t.Fatalf("final backup did not report interrupted data: %v", err)
	}
	if !strings.Contains(logs.String(), "possible interrupted backup") {
		t.Fatal("interrupted backup was not logged")
	}
	data, err := os.ReadFile(stage)
	if err != nil || string(data) != "recovery data" {
		t.Fatalf("recovery data changed: %q, %v", data, err)
	}
}

func TestPendingBackupRecoveryIsVisible(t *testing.T) {
	web, server, client, source, _ := testServer(t)
	repo := filepath.Join(t.TempDir(), "backup")
	if err := backup.Init(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	store, err := backup.Open(context.Background(), repo, source)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Snapshot(context.Background(), new(sync.Mutex)); err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(repo, "projects", "project", ".fir-edit-private-pending")
	if err := os.WriteFile(stage, []byte("pending data"), 0o600); err != nil {
		t.Fatal(err)
	}
	stop, err := server.EnableBackup(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	awaitBackup(t, server, true)
	signIn(t, client, web.URL)
	response, page := request(t, client, http.MethodGet, web.URL+"/", nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(page, "A previous backup needs review.") ||
		strings.Contains(page, repo) || strings.Contains(page, ".fir-edit-private-pending") {
		t.Fatal("pending backup recovery was hidden or exposed private paths")
	}
	if err := stop(); !errors.Is(err, backup.ErrRecoveryRequired) {
		t.Fatalf("final backup did not report pending recovery: %v", err)
	}
	data, err := os.ReadFile(stage)
	if err != nil || string(data) != "pending data" {
		t.Fatalf("pending data changed: %q, %v", data, err)
	}
}

func TestBackupViewClearsRecoveryReason(t *testing.T) {
	server := &Server{backup: &backupState{
		pending: true,
		lastErr: errors.Join(fmt.Errorf("snapshot: %w", backup.ErrInterruptedBackup), errors.New("other error")),
	}}
	if view := server.backupView(); !view.Failed || !view.RecoveryRequired {
		t.Fatal("wrapped recovery error was not classified")
	}
	server.backup.lastErr = errors.New("other error")
	if view := server.backupView(); !view.Failed || view.RecoveryRequired {
		t.Fatal("unrelated backup error was classified as recovery data")
	}
	server.backup.lastErr = nil
	if view := server.backupView(); view.Failed || view.RecoveryRequired {
		t.Fatal("recovery warning was not cleared after success")
	}
}
