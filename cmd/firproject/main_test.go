package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/davidmolnarnet/firproject/internal/backup"
	"github.com/davidmolnarnet/firproject/internal/content"
)

func TestInspectRecoveryCommand(t *testing.T) {
	root := t.TempDir()
	name := ".fir-edit-draft"
	if err := os.WriteFile(filepath.Join(root, name), []byte("pending"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"inspect-recovery", root}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `".fir-edit-draft"`) {
		t.Fatalf("stage path missing or unescaped: %q", stdout.String())
	}
	if !strings.Contains(stdout.String(), "not project validation") {
		t.Fatalf("inspection limitation missing: %q", stdout.String())
	}
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil || string(data) != "pending" {
		t.Fatalf("inspection changed staged data: %q, %v", data, err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"inspect-recovery", filepath.Join(root, "missing")}, &stdout, &stderr); code != 1 || stdout.Len() != 0 {
		t.Fatalf("missing project accepted: exit %d, stdout %q", code, stdout.String())
	}
	stderr.Reset()
	if code := run([]string{"inspect-recovery", root}, failingWriter{}, &stderr); code != 1 || !strings.Contains(stderr.String(), "output failed") {
		t.Fatalf("output failure not reported: exit %d, stderr %q", code, stderr.String())
	}
}

func TestRecoveryInspectionQuotesPaths(t *testing.T) {
	var out bytes.Buffer
	if err := writeRecoveryInspection(&out, content.RecoveryInspection{Stages: []string{".fir-edit-draft\nline"}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `".fir-edit-draft\nline"`) || strings.Contains(out.String(), ".fir-edit-draft\nline") {
		t.Fatalf("stage path was not escaped: %q", out.String())
	}
	out.Reset()
	if err := writeRecoveryInspection(&out, content.RecoveryInspection{}); err != nil ||
		!strings.Contains(out.String(), "No project lock or possible interrupted writes found") ||
		!strings.Contains(out.String(), "not project validation") {
		t.Fatalf("empty inspection was misleading: %q, %v", out.String(), err)
	}
}

func TestShowProject(t *testing.T) {
	root := t.TempDir()
	data := "---\ntype: project\nid: example\ntitle: Example\n---\n\nHello\n"
	if err := os.WriteFile(filepath.Join(root, "project.md"), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"show", root}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	var result struct {
		ID          string `json:"id"`
		Type        string `json:"type"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.ID != "example" || result.Type != "project" || result.Description != "\nHello\n" {
		t.Fatalf("unexpected JSON: %s", stdout.String())
	}
}

func TestShowRejectsInvalidProject(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"show", t.TempDir()}, &stdout, &stderr); code != 1 {
		t.Fatalf("got exit %d, want 1", code)
	}
	if stdout.Len() != 0 || !strings.Contains(stderr.String(), "validation failed") {
		t.Fatalf("unexpected output: stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}

func TestCommandsRejectSymlinkedProjectRootWithTrailingSeparator(t *testing.T) {
	root := t.TempDir()
	data := "---\ntype: project\nid: example\ntitle: Example\n---\n"
	if err := os.WriteFile(filepath.Join(root, "project.md"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "project")
	if err := os.Symlink(root, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	for _, command := range []string{"validate", "show", "serve", "inspect-recovery"} {
		t.Run(command, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run([]string{command, alias + string(os.PathSeparator)}, &stdout, &stderr); code != 1 ||
				stdout.Len() != 0 || !strings.Contains(stderr.String(), "not a symlink") {
				t.Fatalf("symlinked project was not rejected: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
		})
	}
}

func TestCommandsRejectAmbiguousProjectPath(t *testing.T) {
	base := t.TempDir()
	parent, other := filepath.Join(base, "parent"), filepath.Join(base, "other")
	if err := os.MkdirAll(filepath.Join(other, "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(parent, "link")
	if err := os.Symlink(filepath.Join(other, "child"), link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	for _, path := range []string{filepath.Join(parent, "project"), filepath.Join(other, "project")} {
		if err := content.InitProject(path, "project", "Project"); err != nil {
			t.Fatal(err)
		}
	}
	path := link + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "project"
	for _, command := range []string{"validate", "show", "serve", "inspect-recovery"} {
		t.Run(command, func(t *testing.T) {
			args := []string{command, path}
			if command == "serve" {
				args = []string{command, "--auth-file", filepath.Join(base, "missing-auth"), path}
			}
			var stdout, stderr bytes.Buffer
			if code := run(args, &stdout, &stderr); code != 1 || stdout.Len() != 0 ||
				!strings.Contains(stderr.String(), "resolves differently") {
				t.Fatalf("ambiguous path was not rejected: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
		})
	}
	for _, project := range []string{filepath.Join(parent, "project"), filepath.Join(other, "project")} {
		if _, err := os.Lstat(filepath.Join(project, content.ProjectLockName)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("lock created in %q: %v", project, err)
		}
	}
}

func TestUsage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"unknown"}, &stdout, &stderr); code != 2 {
		t.Fatalf("got exit %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "usage:") {
		t.Fatalf("missing usage message: %s", stderr.String())
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("write failed")
}

func TestShowReportsOutputFailure(t *testing.T) {
	root := t.TempDir()
	data := "---\ntype: project\nid: example\ntitle: Example\n---\n"
	if err := os.WriteFile(filepath.Join(root, "project.md"), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}

	var stderr bytes.Buffer
	if code := run([]string{"show", root}, failingWriter{}, &stderr); code != 1 {
		t.Fatalf("got exit %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "output failed") {
		t.Fatalf("missing output error: %s", stderr.String())
	}
}

func TestBackupInitRequiresNewDedicatedDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backup")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"backup-init", path}, &stdout, &stderr); code != 0 {
		t.Fatalf("backup init failed: %s", stderr.String())
	}
	if _, err := os.Stat(filepath.Join(path, ".git")); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if code := run([]string{"backup-init", path}, &stdout, &stderr); code != 1 || stdout.Len() != 0 {
		t.Fatal("existing directory was adopted or failure reported as success")
	}
}

func TestServeRejectsInvalidOptions(t *testing.T) {
	for _, args := range [][]string{
		{"serve"}, {"serve", "--port", "-1", "."}, {"serve", "--port", "65536", "."},
		{"serve", "--unknown", "."}, {"generate-password", "unexpected"}, {"backup-init"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 || stdout.Len() != 0 {
			t.Fatalf("invalid options %v: exit %d, stdout %q", args, code, stdout.String())
		}
	}
}

func TestServeProjectLockHelper(t *testing.T) {
	root := os.Getenv("FIR_TEST_PROJECT_LOCK")
	if root == "" {
		return
	}
	args := []string{"serve"}
	if repo := os.Getenv("FIR_TEST_BACKUP_REPO"); repo != "" {
		args = append(args, "--backup-repo", repo)
	}
	args = append(args, root)
	os.Exit(run(args, os.Stdout, os.Stderr))
}

func TestFinishProjectLockRetainsRecoveryLock(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project")
	if err := content.InitProject(root, "project", "Project"); err != nil {
		t.Fatal(err)
	}
	lock, err := content.AcquireProjectLock(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := finishProjectLock(lock, true); !errors.Is(err, content.ErrWriteRecoveryRequired) || !strings.Contains(err.Error(), "lock retained") {
		t.Fatalf("recovery lock was not reported: %v", err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"serve", root}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "already in use") {
		t.Fatalf("restart ignored the retained lock: exit %d, stderr %q", code, stderr.String())
	}
	inspection, err := content.InspectRecovery(root)
	if err != nil || !inspection.LockPresent {
		t.Fatalf("retained lock not available for inspection: %+v, %v", inspection, err)
	}
	if err := os.Remove(filepath.Join(root, content.ProjectLockName)); err != nil {
		t.Fatal(err)
	}
	replacement, err := content.AcquireProjectLock(root)
	if err != nil {
		t.Fatalf("lock could not be acquired after inspection: %v", err)
	}
	if err := finishProjectLock(replacement, false); err != nil {
		t.Fatalf("normal lock release failed: %v", err)
	}
}

func TestServeExcludesSecondProcessAndPreservesCrashLock(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project")
	if err := content.InitProject(root, "project", "Project"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestServeProjectLockHelper$")
	cmd.Env = append(os.Environ(), "FIR_TEST_PROJECT_LOCK="+root)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	var childErr bytes.Buffer
	cmd.Stderr = &childErr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := false
	t.Cleanup(func() {
		if !done {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "Local preview: http://127.0.0.1:") {
		t.Fatalf("server did not start: %q %v", line, err)
	}
	var output, stderr bytes.Buffer
	if code := run([]string{"serve", root}, &output, &stderr); code != 1 || !strings.Contains(stderr.String(), "already in use") {
		t.Fatalf("second server: exit %d, stderr %q", code, stderr.String())
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	done = true
	stderr.Reset()
	if code := run([]string{"serve", root}, &output, &stderr); code != 1 || !strings.Contains(stderr.String(), "lock needs inspection") {
		t.Fatalf("orphaned lock was ignored: exit %d, stderr %q", code, stderr.String())
	}
	if err := os.Remove(filepath.Join(root, content.ProjectLockName)); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	if code := run([]string{"serve", root}, failingWriter{}, &stderr); code != 1 || !strings.Contains(stderr.String(), "write preview information") {
		t.Fatalf("restart after inspection: exit %d, stderr %q", code, stderr.String())
	}
	if _, err := os.Lstat(filepath.Join(root, content.ProjectLockName)); !os.IsNotExist(err) {
		t.Fatalf("lock remained after startup failure: %v", err)
	}
}

func TestServePreservesReplacedLockOnShutdown(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sending an interrupt to a child process is not supported on Windows")
	}
	root := filepath.Join(t.TempDir(), "project")
	if err := content.InitProject(root, "project", "Project"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestServeProjectLockHelper$")
	cmd.Env = append(os.Environ(), "FIR_TEST_PROJECT_LOCK="+root)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := false
	t.Cleanup(func() {
		if !done {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "Local preview: http://127.0.0.1:") {
		t.Fatalf("server did not start: %q %v", line, err)
	}
	lock := filepath.Join(root, content.ProjectLockName)
	if err := os.Rename(lock, lock+"-original"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	err = cmd.Wait()
	done = true
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 || !strings.Contains(stderr.String(), "server lock was replaced") {
		t.Fatalf("shutdown did not report replaced lock: %v, %q", err, stderr.String())
	}
	if info, err := os.Lstat(lock); err != nil || !info.IsDir() {
		t.Fatalf("replacement lock was not preserved: %v", err)
	}
}

func TestDrainingHandlerWaitsForActiveRequests(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	released := false
	handler := &drainingHandler{handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(started)
		<-release
	})}
	web := httptest.NewServer(handler)
	t.Cleanup(web.Close)
	t.Cleanup(func() {
		if !released {
			close(release)
		}
	})
	requestDone := make(chan struct{})
	go func() {
		response, err := web.Client().Get(web.URL)
		if err == nil {
			_ = response.Body.Close()
		}
		close(requestDone)
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("request did not start")
	}
	if err := web.Config.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-requestDone:
	case <-time.After(5 * time.Second):
		t.Fatal("forced connection close did not finish")
	}
	handler.stop()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("new request accepted during shutdown: %d", response.Code)
	}
	done := make(chan struct{})
	go func() {
		handler.wait()
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("shutdown stopped waiting while a request was active")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	released = true
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown did not complete after the active request finished")
	}
}

func TestServeReportsFinalBackupFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sending an interrupt to a child process is not supported on Windows")
	}
	root := filepath.Join(t.TempDir(), "project")
	if err := content.InitProject(root, "project", "Project"); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(t.TempDir(), "backup")
	if err := backup.Init(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestServeProjectLockHelper$")
	cmd.Env = append(os.Environ(), "FIR_TEST_PROJECT_LOCK="+root, "FIR_TEST_BACKUP_REPO="+repo)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := false
	t.Cleanup(func() {
		if !done {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "Local preview: http://127.0.0.1:") {
		t.Fatalf("server did not start: %q %v", line, err)
	}
	if err := os.WriteFile(filepath.Join(repo, "fir-backup.json"), []byte("invalid marker"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	err = cmd.Wait()
	done = true
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 || !strings.Contains(stderr.String(), "final Git backup:") {
		t.Fatalf("final backup failure not reported: %v, stderr %q", err, stderr.String())
	}
	if _, err := content.LoadProject(root); err != nil {
		t.Fatalf("local project was not preserved: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, content.ProjectLockName)); !os.IsNotExist(err) {
		t.Fatalf("project lock remained after failed backup: %v", err)
	}
}

func TestServeReleasesLockAfterGracefulBackup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sending an interrupt to a child process is not supported on Windows")
	}
	root := filepath.Join(t.TempDir(), "project")
	if err := content.InitProject(root, "project", "Project"); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(t.TempDir(), "backup")
	if err := backup.Init(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestServeProjectLockHelper$")
	cmd.Env = append(os.Environ(), "FIR_TEST_PROJECT_LOCK="+root, "FIR_TEST_BACKUP_REPO="+repo)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := false
	t.Cleanup(func() {
		if !done {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "Local preview: http://127.0.0.1:") {
		t.Fatalf("server did not start: %q %v", line, err)
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	err = cmd.Wait()
	done = true
	if err != nil {
		t.Fatalf("graceful shutdown failed: %v, stderr %q", err, stderr.String())
	}
	if _, err := os.Lstat(filepath.Join(root, content.ProjectLockName)); !os.IsNotExist(err) {
		t.Fatalf("project lock remained after shutdown: %v", err)
	}
	if _, err := content.LoadProject(filepath.Join(repo, "projects", "project")); err != nil {
		t.Fatalf("final backup missing or invalid: %v, stderr %q", err, stderr.String())
	}
	if _, err := os.Lstat(filepath.Join(repo, "projects", "project", content.ProjectLockName)); !os.IsNotExist(err) {
		t.Fatalf("project lock included in final backup: %v", err)
	}
}
