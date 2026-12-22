package backup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/davidmolnarnet/firproject/internal/content"
)

func testProject(t *testing.T, id string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "project")
	if err := content.InitProject(path, id, "Test "+id); err != nil {
		t.Fatal(err)
	}
	return path
}

func testRepository(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "backup")
	if err := Init(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	return path
}

func git(t *testing.T, directory string, args ...string) string {
	t.Helper()
	output, err := runGit(context.Background(), directory, args...)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(output)
}

func storeFor(t *testing.T, repo, source string) *Store {
	t.Helper()
	store, err := Open(context.Background(), repo, source)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func snapshot(t *testing.T, store *Store) {
	t.Helper()
	if err := store.Snapshot(context.Background(), new(sync.Mutex)); err != nil {
		t.Fatal(err)
	}
}

func changeTitle(t *testing.T, project, id, title string) {
	t.Helper()
	item, version, err := content.ReadPlanning(project, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := content.UpdateText(project, id, version, title, item.Description); err != nil {
		t.Fatal(err)
	}
}

func TestSharedAndSeparateBackupRepositories(t *testing.T) {
	repo := testRepository(t)
	first, second := testProject(t, "first"), testProject(t, "second")
	if _, err := content.AddComment(first, "first", "test-user", "Preserved comment"); err != nil {
		t.Fatal(err)
	}
	if _, err := content.AddAttachment(first, "first", "example.txt", strings.NewReader("Preserved attachment")); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err := content.StartTimer(first, "first", "test-user", "Persisted running timer", now); err != nil {
		t.Fatal(err)
	}
	if _, err := content.AddTime(first, "first", "test-user", "Manual record", now.Add(-time.Hour), now, now); err != nil {
		t.Fatal(err)
	}
	firstStore, secondStore := storeFor(t, repo, first), storeFor(t, repo, second)
	snapshot(t, firstStore)
	snapshot(t, secondStore)
	original := git(t, repo, "rev-parse", "HEAD")
	snapshot(t, firstStore)
	if git(t, repo, "rev-parse", "HEAD") != original {
		t.Fatal("unchanged snapshot created a redundant commit")
	}
	changeTitle(t, first, "first", "Updated first")
	snapshot(t, firstStore)
	if git(t, repo, "rev-list", "--count", "HEAD") != "3" {
		t.Fatal("unexpected snapshot history")
	}
	for _, id := range []string{"first", "second"} {
		project, err := content.LoadProject(filepath.Join(repo, "projects", id))
		if err != nil || project.ID != id {
			t.Fatalf("snapshot is not a valid project: %s %v", id, err)
		}
		if id == "first" && (project.Title != "Updated first" || len(project.Children) != 2) {
			t.Fatal("comments, attachment metadata, or current title lost from snapshot")
		}
		if id == "first" && len(project.TimeEntries) != 2 {
			t.Fatal("time tracking records were lost from snapshot")
		}
	}
	if git(t, repo, "status", "--porcelain") != "" {
		t.Fatal("backup left a dirty working tree")
	}
	tracked := git(t, repo, "ls-files")
	if strings.Contains(tracked, "fir-sources") || strings.Contains(tracked, first) {
		t.Fatal("private source registry was committed")
	}
	separate := testRepository(t)
	snapshot(t, storeFor(t, separate, first))
	if git(t, separate, "rev-list", "--count", "HEAD") != "1" {
		t.Fatal("separate per-project repository did not work")
	}
}

func TestBackupDoesNotAdoptOrChangeSourceRepositories(t *testing.T) {
	source := testProject(t, "source")
	git(t, source, "init", "--initial-branch=main")
	git(t, source, "add", "--", "project.md")
	git(t, source, "commit", "-m", "Original source")
	before := git(t, source, "rev-parse", "HEAD")
	if err := Init(context.Background(), source); err == nil {
		t.Fatal("existing directory was adopted as a backup")
	}
	if _, err := Open(context.Background(), source, testProject(t, "other")); err == nil {
		t.Fatal("unmarked source repository was accepted")
	}
	if git(t, source, "rev-parse", "HEAD") != before || git(t, source, "status", "--porcelain") != "" {
		t.Fatal("source repository was modified")
	}
	repo := testRepository(t)
	if _, err := Open(context.Background(), repo, filepath.Dir(repo)); err == nil {
		t.Fatal("nested source and backup accepted")
	}
	valid := testProject(t, "valid")
	t.Setenv("GIT_DIR", filepath.Join(source, ".git"))
	t.Setenv("GIT_WORK_TREE", source)
	snapshot(t, storeFor(t, repo, valid))
	if git(t, source, "rev-parse", "HEAD") != before {
		t.Fatal("ambient Git environment redirected backup into source repository")
	}
}

func TestBackupRejectsSourceIDCollisionsAndUnrelatedStaging(t *testing.T) {
	repo := testRepository(t)
	first := testProject(t, "same")
	snapshot(t, storeFor(t, repo, first))
	before := git(t, repo, "rev-parse", "HEAD")
	other := storeFor(t, repo, testProject(t, "same"))
	if err := other.Snapshot(context.Background(), new(sync.Mutex)); err == nil {
		t.Fatal("a different project overwrote the registered snapshot")
	}
	if git(t, repo, "rev-parse", "HEAD") != before {
		t.Fatal("ID collision changed backup history")
	}
	unrelated := filepath.Join(repo, "projects", "unrelated")
	if err := content.InitProject(unrelated, "unrelated", "Unrelated"); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "--", "projects/unrelated")
	if err := storeFor(t, repo, first).Snapshot(context.Background(), new(sync.Mutex)); err == nil {
		t.Fatal("unrelated staged content was committed")
	}
	if git(t, repo, "rev-parse", "HEAD") != before {
		t.Fatal("unrelated staging changed backup history")
	}
}

func TestRemotePushFailureAndRetry(t *testing.T) {
	repo, source := testRepository(t), testProject(t, "project")
	store := storeFor(t, repo, source)
	snapshot(t, store)
	remote := t.TempDir()
	git(t, remote, "init", "--bare", "--initial-branch=main")
	git(t, repo, "remote", "add", "origin", filepath.Join(t.TempDir(), "missing-remote"))
	changeTitle(t, source, "project", "Saved despite remote failure")
	if err := store.Snapshot(context.Background(), new(sync.Mutex)); err == nil || !strings.Contains(err.Error(), "remote push failed") {
		t.Fatalf("remote failure was not reported: %v", err)
	}
	local := git(t, repo, "rev-parse", "HEAD")
	if git(t, repo, "rev-list", "--count", "HEAD") != "2" {
		t.Fatal("remote failure prevented local commit")
	}
	git(t, repo, "remote", "set-url", "origin", remote)
	snapshot(t, store)
	if git(t, remote, "rev-parse", "refs/heads/main") != local || git(t, repo, "rev-list", "--count", "HEAD") != "2" {
		t.Fatal("retry did not push existing local history")
	}
}

func TestRemoteDivergenceIsNeverForcePushed(t *testing.T) {
	repo, source := testRepository(t), testProject(t, "project")
	remote := t.TempDir()
	git(t, remote, "init", "--bare", "--initial-branch=main")
	git(t, repo, "remote", "add", "origin", remote)
	store := storeFor(t, repo, source)
	snapshot(t, store)
	cloneParent := t.TempDir()
	git(t, cloneParent, "clone", "--", remote, "other")
	clone := filepath.Join(cloneParent, "other")
	if err := os.WriteFile(filepath.Join(clone, "other.txt"), []byte("Changed elsewhere"), 0o600); err != nil {
		t.Fatal(err)
	}
	git(t, clone, "add", "--", "other.txt")
	git(t, clone, "commit", "-m", "Other writer")
	git(t, clone, "push", "--", "origin", "HEAD:refs/heads/main")
	remoteHead := git(t, remote, "rev-parse", "refs/heads/main")
	changeTitle(t, source, "project", "Local edit")
	if err := store.Snapshot(context.Background(), new(sync.Mutex)); err == nil {
		t.Fatal("divergent remote push was not rejected")
	}
	if git(t, remote, "rev-parse", "refs/heads/main") != remoteHead {
		t.Fatal("remote history was overwritten")
	}
	item, _, err := content.ReadPlanning(source, "project")
	if err != nil || item.Title != "Local edit" {
		t.Fatal("remote history was imported into source content")
	}
}

func TestBackupLockAndHooks(t *testing.T) {
	repo, source := testRepository(t), testProject(t, "project")
	store := storeFor(t, repo, source)
	lock := filepath.Join(repo, ".git", "fir-backup.lock")
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := store.Snapshot(context.Background(), new(sync.Mutex)); err == nil {
		t.Fatal("concurrent repository lock was ignored")
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".git", "hooks", "pre-commit"), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	snapshot(t, store)
	if err := os.WriteFile(filepath.Join(repo, ".git", "info", "attributes"), []byte("* filter=unexpected\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Snapshot(context.Background(), new(sync.Mutex)); err == nil {
		t.Fatal("Git attribute processing was not rejected")
	}
}

func TestRemoteTransportValidation(t *testing.T) {
	for _, value := range []string{
		"https://git.example/team/backup.git", "ssh://git@git.example/team/backup.git",
		"git@git.example:team/backup.git", filepath.Join(t.TempDir(), "remote"),
	} {
		if !safeRemote(value) {
			t.Fatalf("valid remote rejected: %s", value)
		}
	}
	for _, value := range []string{
		"https://user:secret@git.example/repo", "https://git.example/repo?token=secret",
		"ext::unexpected", "http://git.example/repo", "-unexpected", "ssh://git:secret@host/repo",
		"https://git.example/first\nhttps://git.example/second",
	} {
		if safeRemote(value) {
			t.Fatal("unsafe or ambiguous remote accepted")
		}
	}
}
