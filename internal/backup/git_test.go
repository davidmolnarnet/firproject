package backup

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/davidmolnarnet/firproject/internal/content"
	"github.com/davidmolnarnet/firproject/internal/fsutil"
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

func TestBackupPreservesPendingSnapshotBeforeNewerContent(t *testing.T) {
	for _, staged := range []bool{false, true} {
		t.Run(map[bool]string{false: "unstaged", true: "staged"}[staged], func(t *testing.T) {
			source, repo := testProject(t, "project"), testRepository(t)
			store := storeFor(t, repo, source)
			snapshot(t, store)
			pending := filepath.Join(repo, "projects", "project")
			changeTitle(t, pending, "project", "Pending snapshot")
			if staged {
				git(t, repo, "add", "--", "projects/project")
			}
			changeTitle(t, source, "project", "Newer content")

			snapshot(t, store)
			if count := git(t, repo, "rev-list", "--count", "HEAD"); count != "3" {
				t.Fatalf("got %s commits, want original, pending and newer", count)
			}
			old := git(t, repo, "show", "HEAD~1:projects/project/project.md")
			latest := git(t, repo, "show", "HEAD:projects/project/project.md")
			if !strings.Contains(old, "Pending snapshot") || !strings.Contains(latest, "Newer content") {
				t.Fatal("pending or newer content was lost")
			}
			if status := git(t, repo, "status", "--porcelain"); status != "" {
				t.Fatalf("backup left pending changes: %q", status)
			}
		})
	}
}

func TestBackupPushesPreservedPendingHistory(t *testing.T) {
	source, repo := testProject(t, "project"), testRepository(t)
	store := storeFor(t, repo, source)
	snapshot(t, store)
	pending := filepath.Join(repo, "projects", "project")
	changeTitle(t, pending, "project", "Pending snapshot")
	git(t, repo, "add", "--", "projects/project")
	changeTitle(t, source, "project", "Newer content")

	remote := t.TempDir()
	git(t, remote, "init", "--bare", "--initial-branch=main")
	git(t, repo, "remote", "add", "origin", remote)
	snapshot(t, store)
	if git(t, repo, "rev-parse", "HEAD") != git(t, remote, "rev-parse", "refs/heads/main") {
		t.Fatal("remote did not receive the current backup")
	}
	if !strings.Contains(git(t, remote, "show", "main~1:projects/project/project.md"), "Pending snapshot") {
		t.Fatal("remote did not receive the preserved pending snapshot")
	}
}

func TestBackupPreservesIgnoredUntrackedPendingContent(t *testing.T) {
	source, repo := testProject(t, "project"), testRepository(t)
	store := storeFor(t, repo, source)
	snapshot(t, store)
	if err := os.WriteFile(filepath.Join(repo, ".git", "info", "exclude"), []byte("projects/project/comments/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pending := filepath.Join(repo, "projects", "project")
	comment, err := content.AddComment(pending, "project", "user", "Pending comment")
	if err != nil {
		t.Fatal(err)
	}
	if status := git(t, repo, "status", "--porcelain"); status != "" {
		t.Fatalf("test comment was not ignored: %q", status)
	}
	changeTitle(t, source, "project", "Newer content")
	snapshot(t, store)
	path := "HEAD~1:projects/project/comments/" + comment + "/comment.md"
	if !strings.Contains(git(t, repo, "show", path), "Pending comment") {
		t.Fatal("ignored pending content was not preserved")
	}
}

func TestBackupPreservesInterruptedFirstSnapshot(t *testing.T) {
	for _, staged := range []bool{false, true} {
		t.Run(map[bool]string{false: "unstaged", true: "staged"}[staged], func(t *testing.T) {
			source, repo := testProject(t, "project"), testRepository(t)
			store := storeFor(t, repo, source)
			if err := store.bindSource(); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(repo, "projects"), 0o700); err != nil {
				t.Fatal(err)
			}
			pending := filepath.Join(repo, "projects", "project")
			if err := content.InitProject(pending, "project", "First pending"); err != nil {
				t.Fatal(err)
			}
			if staged {
				git(t, repo, "add", "--", "fir-backup.json", "projects/project")
			}
			changeTitle(t, source, "project", "Current content")
			snapshot(t, store)
			if git(t, repo, "rev-list", "--count", "HEAD") != "2" ||
				!strings.Contains(git(t, repo, "show", "HEAD~1:projects/project/project.md"), "First pending") ||
				!strings.Contains(git(t, repo, "show", "HEAD:projects/project/project.md"), "Current content") {
				t.Fatal("interrupted first snapshot was not preserved before current content")
			}
		})
	}
}

func TestBackupRefusesAmbiguousPendingSnapshot(t *testing.T) {
	source, repo := testProject(t, "project"), testRepository(t)
	store := storeFor(t, repo, source)
	snapshot(t, store)
	before := git(t, repo, "rev-parse", "HEAD")
	pending := filepath.Join(repo, "projects", "project")
	changeTitle(t, pending, "project", "Staged content")
	git(t, repo, "add", "--", "projects/project")
	changeTitle(t, pending, "project", "Unstaged content")
	changeTitle(t, source, "project", "Newer content")
	err := store.Snapshot(context.Background(), new(sync.Mutex))
	if !errors.Is(err, ErrRecoveryRequired) || !strings.Contains(err.Error(), "pending backup snapshot") {
		t.Fatalf("ambiguous pending backup was accepted: %v", err)
	}
	if git(t, repo, "rev-parse", "HEAD") != before {
		t.Fatal("backup committed an ambiguous snapshot")
	}
	if staged := git(t, repo, "show", ":projects/project/project.md"); !strings.Contains(staged, "Staged content") {
		t.Fatal("staged content was overwritten")
	}
	item, _, err := content.ReadPlanning(pending, "project")
	if err != nil || item.Title != "Unstaged content" {
		t.Fatalf("working snapshot was overwritten: %v", err)
	}
}

func TestBackupRefusesInvalidPendingSnapshot(t *testing.T) {
	source, repo := testProject(t, "project"), testRepository(t)
	store := storeFor(t, repo, source)
	snapshot(t, store)
	before := git(t, repo, "rev-parse", "HEAD")
	stage := filepath.Join(repo, "projects", "project", ".fir-edit-pending")
	if err := os.WriteFile(stage, []byte("unpublished backup data"), 0o600); err != nil {
		t.Fatal(err)
	}
	changeTitle(t, source, "project", "Newer content")
	err := store.Snapshot(context.Background(), new(sync.Mutex))
	if !errors.Is(err, ErrRecoveryRequired) || !strings.Contains(err.Error(), "validate pending backup snapshot") {
		t.Fatalf("invalid pending backup was accepted: %v", err)
	}
	if git(t, repo, "rev-parse", "HEAD") != before {
		t.Fatal("backup committed an invalid snapshot")
	}
	data, err := os.ReadFile(stage)
	if err != nil || string(data) != "unpublished backup data" {
		t.Fatalf("pending data changed: %q, %v", data, err)
	}
}

func TestBackupPreservesLegacyWorkingSnapshot(t *testing.T) {
	source, repo := testProject(t, "project"), testRepository(t)
	store := storeFor(t, repo, source)
	snapshot(t, store)
	before := git(t, repo, "rev-parse", "HEAD")
	list := filepath.Join(repo, "projects", "project", "lists", "old")
	if err := os.MkdirAll(list, 0o700); err != nil {
		t.Fatal(err)
	}
	data := []byte("---\ntype: list\nid: old\ntitle: Old list\n---\n\nKeep this content.\n")
	path := filepath.Join(list, "list.md")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	err := store.Snapshot(context.Background(), new(sync.Mutex))
	if !errors.Is(err, ErrRecoveryRequired) || !strings.Contains(err.Error(), "legacy Task List") {
		t.Fatalf("legacy backup was not explicitly rejected: %v", err)
	}
	after, readErr := os.ReadFile(path)
	if readErr != nil || string(after) != string(data) || git(t, repo, "rev-parse", "HEAD") != before {
		t.Fatal("legacy working snapshot or history was changed")
	}
}

func TestBackupPreservesInterruptedSource(t *testing.T) {
	source, repo := testProject(t, "project"), testRepository(t)
	store := storeFor(t, repo, source)
	snapshot(t, store)
	before := git(t, repo, "rev-parse", "HEAD")
	stage := filepath.Join(source, ".fir-edit-pending")
	if err := os.WriteFile(stage, []byte("unpublished data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Snapshot(context.Background(), new(sync.Mutex)); err == nil || !strings.Contains(err.Error(), "possible interrupted write") {
		t.Fatalf("backup accepted interrupted source: %v", err)
	}
	if git(t, repo, "rev-parse", "HEAD") != before {
		t.Fatal("backup history changed while the source needed recovery")
	}
	data, err := os.ReadFile(stage)
	if err != nil || string(data) != "unpublished data" {
		t.Fatalf("staged data changed: %q, %v", data, err)
	}
	if err := os.Rename(stage, filepath.Join(t.TempDir(), "preserved")); err != nil {
		t.Fatal(err)
	}
	snapshot(t, store)
}

type cancelSnapshotLock struct {
	cancel   context.CancelFunc
	unlocked bool
}

func (l *cancelSnapshotLock) Lock()   { l.cancel() }
func (l *cancelSnapshotLock) Unlock() { l.unlocked = true }

func TestCancelledSnapshotPreservesExistingBackup(t *testing.T) {
	source, repo := testProject(t, "project"), testRepository(t)
	store := storeFor(t, repo, source)
	snapshot(t, store)
	before := git(t, repo, "rev-parse", "HEAD")
	changeTitle(t, source, "project", "Newer content")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lock := &cancelSnapshotLock{cancel: cancel}
	if err := store.Snapshot(ctx, lock); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled snapshot was not reported: %v", err)
	}
	if !lock.unlocked || git(t, repo, "rev-parse", "HEAD") != before || git(t, repo, "status", "--porcelain") != "" {
		t.Fatal("cancelled snapshot changed existing backup or retained the source lock")
	}
	snapshot(t, store)
	if !strings.Contains(git(t, repo, "show", "HEAD:projects/project/project.md"), "Newer content") {
		t.Fatal("backup did not resume after cancellation")
	}
}

func TestSnapshotDirectorySyncFailurePreservesExistingBackup(t *testing.T) {
	source, repo := testProject(t, "project"), testRepository(t)
	store := storeFor(t, repo, source)
	snapshot(t, store)
	before := git(t, repo, "rev-parse", "HEAD")
	changeTitle(t, source, "project", "Newer content")
	syncErr := errors.New("directory sync failed")
	err := store.snapshotWithSync(context.Background(), new(sync.Mutex), func(*os.Root, string) error {
		return syncErr
	})
	if !errors.Is(err, syncErr) || !strings.Contains(err.Error(), "sync staged backup directory") {
		t.Fatalf("directory sync failure was not reported: %v", err)
	}
	if git(t, repo, "rev-parse", "HEAD") != before || git(t, repo, "status", "--porcelain") != "" {
		t.Fatal("failed directory sync changed the existing backup")
	}
	if err := checkInterruptedBackup(repo); err != nil {
		t.Fatalf("failed snapshot left a recovery stage: %v", err)
	}
	snapshot(t, store)
	if !strings.Contains(git(t, repo, "show", "HEAD:projects/project/project.md"), "Newer content") {
		t.Fatal("backup did not resume after the sync failure")
	}
}

func TestSnapshotCancellationDuringDirectorySyncPreservesExistingBackup(t *testing.T) {
	source, repo := testProject(t, "project"), testRepository(t)
	store := storeFor(t, repo, source)
	snapshot(t, store)
	before := git(t, repo, "rev-parse", "HEAD")
	changeTitle(t, source, "project", "Newer content")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	err := store.snapshotWithSync(ctx, new(sync.Mutex), func(*os.Root, string) error {
		calls++
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("cancellation during sync: calls %d, error %v", calls, err)
	}
	if git(t, repo, "rev-parse", "HEAD") != before || git(t, repo, "status", "--porcelain") != "" {
		t.Fatal("cancelled directory sync changed the existing backup")
	}
	snapshot(t, store)
	if !strings.Contains(git(t, repo, "show", "HEAD:projects/project/project.md"), "Newer content") {
		t.Fatal("backup did not resume after cancellation")
	}
}

func TestCopyProjectSyncsDirectoriesChildrenFirst(t *testing.T) {
	source, destination := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(source, "parent", "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "parent", "child", "file"), []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	var synced []string
	err := copyProject(context.Background(), source, destination, func(root *os.Root, name string) error {
		synced = append(synced, name)
		return fsutil.SyncDirectory(root, name)
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join("parent", "child"), "parent", "."}
	if len(synced) != len(want) {
		t.Fatalf("synced directories %v, want %v", synced, want)
	}
	for i := range want {
		if synced[i] != want[i] {
			t.Fatalf("synced directories %v, want %v", synced, want)
		}
	}
}

type replacingBackupStageLock struct {
	t        *testing.T
	repo     string
	stage    string
	unlocked bool
}

func (l *replacingBackupStageLock) Lock() {
	l.t.Helper()
	gitDir := filepath.Join(l.repo, ".git")
	entries, err := os.ReadDir(gitDir)
	if err != nil {
		l.t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "fir-stage-") {
			l.stage = filepath.Join(gitDir, entry.Name())
			break
		}
	}
	if l.stage == "" {
		l.t.Fatal("snapshot stage not found")
	}
	if err := os.Rename(l.stage, filepath.Join(gitDir, "preserved-stage")); err != nil {
		l.t.Fatal(err)
	}
	if err := os.Mkdir(l.stage, 0o700); err != nil {
		l.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(l.stage, "keep"), []byte("recovery data"), 0o600); err != nil {
		l.t.Fatal(err)
	}
}

func (l *replacingBackupStageLock) Unlock() { l.unlocked = true }

type replaceStageOnUnlock struct{ lock *replacingBackupStageLock }

func (l *replaceStageOnUnlock) Lock() {}
func (l *replaceStageOnUnlock) Unlock() {
	l.lock.Lock()
	l.lock.Unlock()
}

func TestBackupPreservesReplacedStage(t *testing.T) {
	for _, afterCopy := range []bool{false, true} {
		t.Run(map[bool]string{false: "before copy", true: "before publication"}[afterCopy], func(t *testing.T) {
			source, repo := testProject(t, "project"), testRepository(t)
			store := storeFor(t, repo, source)
			snapshot(t, store)
			before := git(t, repo, "rev-parse", "HEAD")
			changeTitle(t, source, "project", "Newer content")
			lock := &replacingBackupStageLock{t: t, repo: repo}
			var sourceLock sync.Locker = lock
			if afterCopy {
				sourceLock = &replaceStageOnUnlock{lock: lock}
			}
			err := store.Snapshot(context.Background(), sourceLock)
			if !errors.Is(err, ErrInterruptedBackup) || !strings.Contains(err.Error(), "was replaced") || !lock.unlocked {
				t.Fatalf("replaced stage was not reported: %v", err)
			}
			data, readErr := os.ReadFile(filepath.Join(lock.stage, "keep"))
			if readErr != nil || string(data) != "recovery data" {
				t.Fatalf("replacement was removed or changed: %q, %v", data, readErr)
			}
			original := filepath.Join(repo, ".git", "preserved-stage")
			if _, err := os.Stat(original); err != nil {
				t.Fatalf("original stage was not preserved: %v", err)
			}
			if afterCopy {
				data, err := os.ReadFile(filepath.Join(original, "project.md"))
				if err != nil || !strings.Contains(string(data), "Newer content") {
					t.Fatalf("copied stage was not preserved: %q, %v", data, err)
				}
			}
			if git(t, repo, "rev-parse", "HEAD") != before || git(t, repo, "status", "--porcelain") != "" {
				t.Fatal("backup history or working snapshot changed")
			}
			if err := store.Snapshot(context.Background(), new(sync.Mutex)); !errors.Is(err, ErrInterruptedBackup) {
				t.Fatalf("remaining stage did not block retry: %v", err)
			}
		})
	}
}

func TestRemoveOwnedBackupStagePreservesReplacement(t *testing.T) {
	parent := t.TempDir()
	path := filepath.Join(parent, "fir-stage-test-previous")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, filepath.Join(parent, "original")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "keep"), []byte("replacement"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeOwnedBackupStage(path, info); !errors.Is(err, ErrInterruptedBackup) {
		t.Fatalf("replacement was not reported: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(path, "keep"))
	if err != nil || string(data) != "replacement" {
		t.Fatalf("replacement was removed or changed: %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(parent, "original")); err != nil {
		t.Fatalf("original was removed: %v", err)
	}
}

func TestRemoveOwnedBackupStageFailureRequiresRecovery(t *testing.T) {
	parent := t.TempDir()
	path := filepath.Join(parent, "fir-stage-test")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	dataPath := filepath.Join(path, "data")
	if err := os.WriteFile(dataPath, []byte("recovery data"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	removeErr := errors.New("remove failed")
	err = removeOwnedBackupStageWith(path, info, func(got string) error {
		if got != path {
			t.Errorf("remove called with %q, want %q", got, path)
		}
		return removeErr
	})
	if !errors.Is(err, removeErr) || !errors.Is(err, ErrInterruptedBackup) || !errors.Is(err, ErrRecoveryRequired) {
		t.Fatalf("cleanup failure did not require recovery: %v", err)
	}
	data, err := os.ReadFile(dataPath)
	if err != nil || string(data) != "recovery data" {
		t.Fatalf("recovery data changed: %q, %v", data, err)
	}
}

func TestBackupRefusesInterruptedRepositoryStages(t *testing.T) {
	for _, name := range []string{"fir-stage-pending", "fir-stage-pending-previous", "fir-sources-pending"} {
		t.Run(name, func(t *testing.T) {
			source, repo := testProject(t, "project"), testRepository(t)
			store := storeFor(t, repo, source)
			snapshot(t, store)
			before := git(t, repo, "rev-parse", "HEAD")
			changeTitle(t, source, "project", "Newer content")
			stage := filepath.Join(repo, ".git", name)
			if err := os.WriteFile(stage, []byte("unpublished"), 0o600); err != nil {
				t.Fatal(err)
			}
			err := store.Snapshot(context.Background(), new(sync.Mutex))
			if !errors.Is(err, ErrInterruptedBackup) || !strings.Contains(err.Error(), name) {
				t.Fatalf("interrupted backup was not reported: %v", err)
			}
			if git(t, repo, "rev-parse", "HEAD") != before {
				t.Fatal("backup history changed while a stage required inspection")
			}
			data, err := os.ReadFile(stage)
			if err != nil || string(data) != "unpublished" {
				t.Fatalf("recovery data changed: %q, %v", data, err)
			}
			if err := os.Rename(stage, filepath.Join(t.TempDir(), name)); err != nil {
				t.Fatal(err)
			}
			snapshot(t, store)
			if !strings.Contains(git(t, repo, "show", "HEAD:projects/project/project.md"), "Newer content") {
				t.Fatal("backup did not resume after recovery entry was preserved")
			}
		})
	}
}

func TestBackupDoesNotBindSourceDuringInterruptedRegistryWrite(t *testing.T) {
	source, repo := testProject(t, "project"), testRepository(t)
	store := storeFor(t, repo, source)
	stage := filepath.Join(repo, ".git", "fir-sources-interrupted")
	if err := os.WriteFile(stage, []byte("registry draft"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Snapshot(context.Background(), new(sync.Mutex)); err == nil || !strings.Contains(err.Error(), "possible interrupted backup") {
		t.Fatalf("interrupted registry was not reported: %v", err)
	}
	for _, path := range []string{filepath.Join(repo, ".git", "fir-sources.json"), filepath.Join(repo, ".git", "fir-backup.lock"), filepath.Join(repo, "projects")} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Errorf("unexpected entry after blocked backup %s: %v", path, err)
		}
	}
	data, err := os.ReadFile(stage)
	if err != nil || string(data) != "registry draft" {
		t.Fatalf("registry draft changed: %q, %v", data, err)
	}
}

func TestBackupRegistryStagePreservesReplacement(t *testing.T) {
	for _, replacement := range []string{"file", "directory", "symlink"} {
		for _, failWrite := range []bool{false, true} {
			name := replacement + "/publication"
			if failWrite {
				name = replacement + "/cleanup"
			}
			t.Run(name, func(t *testing.T) {
				dir := t.TempDir()
				stage, err := os.CreateTemp(dir, "fir-sources-")
				if err != nil {
					t.Fatal(err)
				}
				stagePath := stage.Name()
				if failWrite {
					if err := stage.Close(); err != nil {
						t.Fatal(err)
					}
					stage, err = os.Open(stagePath)
					if err != nil {
						t.Fatal(err)
					}
				}
				original := filepath.Join(dir, "original")
				if err := os.Rename(stagePath, original); err != nil {
					stage.Close()
					t.Skipf("cannot move an open file: %v", err)
				}
				switch replacement {
				case "file":
					err = os.WriteFile(stagePath, []byte("replacement"), 0o600)
				case "directory":
					err = os.Mkdir(stagePath, 0o700)
				case "symlink":
					err = os.Symlink(original, stagePath)
					if err != nil {
						stage.Close()
						t.Skipf("symlinks unavailable: %v", err)
					}
				}
				if err != nil {
					stage.Close()
					t.Fatal(err)
				}
				target := filepath.Join(dir, "fir-sources.json")
				if err := os.WriteFile(target, []byte("existing registry"), 0o600); err != nil {
					stage.Close()
					t.Fatal(err)
				}
				err = publishBackupSourceRegistry(stage, target, []byte("new registry"))
				if !errors.Is(err, ErrInterruptedBackup) {
					t.Fatalf("replacement was not reported for recovery: %v", err)
				}
				if failWrite && !strings.Contains(err.Error(), "write backup source registry") {
					t.Fatalf("write failure was not preserved: %v", err)
				}
				if _, err := os.Lstat(stagePath); err != nil {
					t.Fatalf("replacement was removed: %v", err)
				}
				originalContent := "new registry"
				if failWrite {
					originalContent = ""
				}
				for path, want := range map[string]string{original: originalContent, target: "existing registry"} {
					got, err := os.ReadFile(path)
					if err != nil || string(got) != want {
						t.Errorf("%s = %q, %v; want %q", path, got, err, want)
					}
				}
				if replacement == "file" {
					got, err := os.ReadFile(stagePath)
					if err != nil || string(got) != "replacement" {
						t.Errorf("replacement changed: %q, %v", got, err)
					}
				}
			})
		}
	}
}

func TestBackupPreservesInterruptedSnapshotReplacement(t *testing.T) {
	source, repo := testProject(t, "project"), testRepository(t)
	store := storeFor(t, repo, source)
	snapshot(t, store)
	before := git(t, repo, "rev-parse", "HEAD")
	destination := filepath.Join(repo, "projects", "project")
	previous := filepath.Join(repo, ".git", "fir-stage-interrupted-previous")
	if err := os.Rename(destination, previous); err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(repo, ".git", "fir-stage-interrupted")
	if err := content.InitProject(stage, "project", "Unpublished snapshot"); err != nil {
		t.Fatal(err)
	}
	err := store.Snapshot(context.Background(), new(sync.Mutex))
	if err == nil || !strings.Contains(err.Error(), "possible interrupted backup") {
		t.Fatalf("interrupted replacement was not reported: %v", err)
	}
	if git(t, repo, "rev-parse", "HEAD") != before {
		t.Fatal("history changed during interrupted replacement")
	}
	for path, title := range map[string]string{previous: "Test project", stage: "Unpublished snapshot"} {
		project, err := content.LoadProject(path)
		if err != nil || project.Title != title {
			t.Fatalf("recovery snapshot %s changed: %+v, %v", path, project, err)
		}
	}
	if _, err := os.Lstat(destination); !os.IsNotExist(err) {
		t.Fatalf("destination was recreated before recovery: %v", err)
	}
	if err := os.Rename(stage, filepath.Join(t.TempDir(), "preserved")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(previous, destination); err != nil {
		t.Fatal(err)
	}
	changeTitle(t, source, "project", "After recovery")
	snapshot(t, store)
	if !strings.Contains(git(t, repo, "show", "HEAD:projects/project/project.md"), "After recovery") {
		t.Fatal("backup did not resume after manual recovery")
	}
}

func TestRestoreEarlierGitSnapshot(t *testing.T) {
	source, repo := testProject(t, "project"), testRepository(t)
	task, err := content.CreateItem(source, "project", content.NewItem{Type: "task", Title: "Task"})
	if err != nil {
		t.Fatal(err)
	}
	nested, err := content.CreateItem(source, task, content.NewItem{Type: "task", Title: "Nested task", Description: "Original body"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := content.AddComment(source, nested, "user", "Original comment"); err != nil {
		t.Fatal(err)
	}
	attachment, err := content.AddAttachment(source, nested, "file.txt", strings.NewReader("attachment content"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	timer, err := content.StartTimer(source, nested, "user", "Original timer", now)
	if err != nil {
		t.Fatal(err)
	}
	store := storeFor(t, repo, source)
	snapshot(t, store)
	previous := git(t, repo, "rev-parse", "HEAD")
	project, err := content.LoadProject(source)
	if err != nil {
		t.Fatal(err)
	}
	_, running, found := content.ActiveTimer(project, "user")
	if !found || running.ID != timer {
		t.Fatal("original running timer not found")
	}
	if err := content.StopTimer(source, nested, timer, "user", running.Revision, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	changeTitle(t, source, nested, "Changed task")
	snapshot(t, store)

	clone := filepath.Join(t.TempDir(), "restored-backup")
	git(t, repo, "clone", "--no-local", "--", repo, clone)
	git(t, clone, "checkout", "--detach", previous)
	restored := filepath.Join(t.TempDir(), "restored-project")
	if err := copyProject(context.Background(), filepath.Join(clone, "projects", "project"), restored, fsutil.SyncDirectory); err != nil {
		t.Fatalf("copy restored project: %v", err)
	}
	restoredProject, err := content.LoadProject(restored)
	if err != nil {
		t.Fatalf("restore is not a valid project: %v", err)
	}
	item, _, err := content.ReadPlanning(restored, nested)
	if err != nil || item.Title != "Nested task" || item.Description != "\nOriginal body\n" {
		t.Fatalf("nested task was not restored: %+v, %v", item, err)
	}
	foundComment := false
	for _, child := range item.Children {
		if child.Type == "comment" && strings.Contains(child.Description, "Original comment") {
			foundComment = true
		}
	}
	if !foundComment {
		t.Fatal("item comment was not restored")
	}
	owner, entry, found := content.ActiveTimer(restoredProject, "user")
	if !found || owner.ID != nested || entry.ID != timer || entry.Notes != "Original timer" {
		t.Fatal("running timer was not restored")
	}
	file, name, size, err := content.OpenAttachment(restored, attachment)
	if err != nil {
		t.Fatal(err)
	}
	data, readErr := io.ReadAll(file)
	closeErr := file.Close()
	if readErr != nil || closeErr != nil || name != "file.txt" || size != int64(len("attachment content")) || string(data) != "attachment content" {
		t.Fatalf("attachment was not restored: name %q size %d read %v close %v", name, size, readErr, closeErr)
	}
	updated, _, err := content.ReadPlanning(source, nested)
	if err != nil || updated.Title != "Changed task" {
		t.Fatalf("restore changed live project: %v", err)
	}

	lock, err := content.AcquireProjectLock(restored)
	if err != nil {
		t.Fatalf("lock restored project: %v", err)
	}
	t.Cleanup(func() {
		if err := lock.Close(); err != nil {
			t.Errorf("release restored project lock: %v", err)
		}
	})
	if err := content.StopTimer(restored, nested, timer, "user", entry.Revision, now.Add(2*time.Minute)); err != nil {
		t.Fatalf("stop restored timer: %v", err)
	}
	changeTitle(t, restored, nested, "Continued after restore")
	oldHead := git(t, repo, "rev-parse", "HEAD")
	oldStore := storeFor(t, repo, restored)
	if err := oldStore.Snapshot(context.Background(), new(sync.Mutex)); err == nil || !strings.Contains(err.Error(), "another source project") {
		t.Fatalf("old repository accepted a different source: %v", err)
	}
	if git(t, repo, "rev-parse", "HEAD") != oldHead {
		t.Fatal("attempt to reuse old repository changed its history")
	}
	newRepo := testRepository(t)
	snapshot(t, storeFor(t, newRepo, restored))
	newSnapshot := filepath.Join(newRepo, "projects", "project")
	newProject, err := content.LoadProject(newSnapshot)
	if err != nil {
		t.Fatalf("load new backup after restore: %v", err)
	}
	newItem, _, err := content.ReadPlanning(newSnapshot, nested)
	if err != nil || newItem.Title != "Continued after restore" {
		t.Fatalf("continued work missing from new backup: %+v, %v", newItem, err)
	}
	if _, _, found := content.ActiveTimer(newProject, "user"); found {
		t.Fatal("new backup still has a running timer")
	}
	if _, err := os.Lstat(filepath.Join(newSnapshot, content.ProjectLockName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("restored server lock was included in new backup: %v", err)
	}
	secondClone := filepath.Join(t.TempDir(), "second-restore")
	git(t, newRepo, "clone", "--no-local", "--", newRepo, secondClone)
	secondSnapshot := filepath.Join(secondClone, "projects", "project")
	secondItem, _, err := content.ReadPlanning(secondSnapshot, nested)
	if err != nil || secondItem.Title != "Continued after restore" || len(secondItem.TimeEntries) != 1 {
		t.Fatalf("continued work missing from committed backup: %+v, %v", secondItem, err)
	}
	stopped := secondItem.TimeEntries[0]
	if stopped.ID != timer || stopped.Notes != "Original timer" || stopped.Finished != now.Add(2*time.Minute).Format(time.RFC3339Nano) {
		t.Fatalf("stopped timer missing from committed backup: %+v", stopped)
	}
	secondFile, secondName, _, err := content.OpenAttachment(secondSnapshot, attachment)
	if err != nil {
		t.Fatalf("open attachment from committed backup: %v", err)
	}
	secondData, readErr := io.ReadAll(secondFile)
	closeErr = secondFile.Close()
	if readErr != nil || closeErr != nil || secondName != "file.txt" || string(secondData) != "attachment content" {
		t.Fatalf("attachment missing from committed backup: name %q read %v close %v", secondName, readErr, closeErr)
	}
	updated, _, err = content.ReadPlanning(source, nested)
	if err != nil || updated.Title != "Changed task" || git(t, repo, "rev-parse", "HEAD") != oldHead {
		t.Fatalf("continuing after restore changed the original project or backup: %v", err)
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

type blockingBackupSourceLock struct {
	entered chan struct{}
	release chan struct{}
}

func (l *blockingBackupSourceLock) Lock() {
	close(l.entered)
	<-l.release
}

func (l *blockingBackupSourceLock) Unlock() {}

func TestSharedBackupRetriesConcurrentProjectSnapshot(t *testing.T) {
	repo := testRepository(t)
	first, second := testProject(t, "first"), testProject(t, "second")
	firstStore, secondStore := storeFor(t, repo, first), storeFor(t, repo, second)
	remote := t.TempDir()
	git(t, remote, "init", "--bare", "--initial-branch=main")
	git(t, repo, "remote", "add", "origin", remote)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	lock := &blockingBackupSourceLock{entered: make(chan struct{}), release: make(chan struct{})}
	var release sync.Once
	done := make(chan error, 1)
	go func() {
		defer close(done)
		done <- firstStore.Snapshot(ctx, lock)
	}()
	defer func() {
		release.Do(func() { close(lock.release) })
		cancel()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Error("first snapshot did not stop")
		}
	}()
	select {
	case <-lock.entered:
	case err := <-done:
		t.Fatalf("first snapshot stopped before copying: %v", err)
	case <-ctx.Done():
		t.Fatalf("first snapshot did not acquire the repository lock: %v", ctx.Err())
	}
	if err := secondStore.Snapshot(ctx, new(sync.Mutex)); !errors.Is(err, os.ErrExist) || errors.Is(err, ErrRecoveryRequired) {
		t.Fatalf("concurrent snapshot was not safely deferred: %v", err)
	}
	release.Do(func() { close(lock.release) })
	if err := <-done; err != nil {
		t.Fatalf("first snapshot failed: %v", err)
	}
	if err := secondStore.Snapshot(ctx, new(sync.Mutex)); err != nil {
		t.Fatalf("second snapshot did not succeed after retry: %v", err)
	}
	for _, id := range []string{"first", "second"} {
		path := "main:projects/" + id + "/project.md"
		if !strings.Contains(git(t, remote, "show", path), "Test "+id) {
			t.Fatalf("remote backup lost project %q", id)
		}
	}
	if git(t, repo, "rev-parse", "HEAD") != git(t, remote, "rev-parse", "refs/heads/main") ||
		git(t, repo, "status", "--porcelain") != "" {
		t.Fatal("shared backup history or working tree was not clean after retry")
	}
}

func TestBackupExcludesProjectServerLock(t *testing.T) {
	project := testProject(t, "locked")
	lock, err := content.AcquireProjectLock(project)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := lock.Close(); err != nil {
			t.Error(err)
		}
	}()
	repo := testRepository(t)
	snapshot(t, storeFor(t, repo, project))
	if _, err := os.Lstat(filepath.Join(repo, "projects", "locked", content.ProjectLockName)); !os.IsNotExist(err) {
		t.Fatalf("server lock included in snapshot: %v", err)
	}
	if strings.Contains(git(t, repo, "ls-files"), content.ProjectLockName) {
		t.Fatal("server lock included in Git history")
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

func TestBackupInitUsesActualPathThroughSymlinkParent(t *testing.T) {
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
	existing := filepath.Join(parent, "backup")
	if err := content.InitProject(existing, "source", "Source"); err != nil {
		t.Fatal(err)
	}
	git(t, existing, "init", "--initial-branch=main")
	git(t, existing, "add", "--", "project.md")
	git(t, existing, "commit", "-m", "Original source")
	before := git(t, existing, "rev-parse", "HEAD")
	path := link + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "backup"
	if err := Init(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	actual := filepath.Join(other, "backup")
	if _, err := os.Stat(filepath.Join(actual, ".git")); err != nil {
		t.Fatalf("new backup not initialized at the requested location: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(existing, markerName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("existing repository was modified: %v", err)
	}
	if git(t, existing, "rev-parse", "HEAD") != before || git(t, existing, "status", "--porcelain") != "" {
		t.Fatal("existing repository changed during backup initialization")
	}
	store, err := Open(context.Background(), path, testProject(t, "project"))
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(actual)
	if err != nil {
		t.Fatal(err)
	}
	if store.directory != resolved {
		t.Fatalf("opened backup %q, want %q", store.directory, resolved)
	}
}

func TestBackupOpenRejectsSymlinkProjectRoot(t *testing.T) {
	source, repo := testProject(t, "project"), testRepository(t)
	link := filepath.Join(t.TempDir(), "project")
	if err := os.Symlink(source, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := Open(context.Background(), repo, link); err == nil {
		t.Fatal("symlinked project root was accepted")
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
	if err := store.Snapshot(context.Background(), new(sync.Mutex)); err == nil || errors.Is(err, ErrRecoveryRequired) {
		t.Fatalf("concurrent repository lock was ignored or classified as recovery: %v", err)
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

type replacingSourceLock struct {
	t    *testing.T
	path string
}

func (l *replacingSourceLock) Lock() {
	l.t.Helper()
	if err := os.Rename(l.path, l.path+"-original"); err != nil {
		l.t.Fatal(err)
	}
	if err := os.Mkdir(l.path, 0o700); err != nil {
		l.t.Fatal(err)
	}
}

func (l *replacingSourceLock) Unlock() {}

func TestBackupPreservesReplacedLock(t *testing.T) {
	repo, source := testRepository(t), testProject(t, "project")
	store := storeFor(t, repo, source)
	lock := filepath.Join(repo, ".git", "fir-backup.lock")
	err := store.Snapshot(context.Background(), &replacingSourceLock{t: t, path: lock})
	if !errors.Is(err, ErrRecoveryRequired) || !strings.Contains(err.Error(), "backup lock was replaced") {
		t.Fatalf("replaced lock was not reported: %v", err)
	}

	if info, err := os.Lstat(lock); err != nil || !info.IsDir() {
		t.Fatalf("replacement lock was not preserved: %v", err)
	}
	if err := store.Snapshot(context.Background(), new(sync.Mutex)); err == nil {
		t.Fatal("second backup ignored the replacement lock")
	}
}

type populatedBackupLock struct {
	t    *testing.T
	path string
}

func (l *populatedBackupLock) Lock() {
	l.t.Helper()
	if err := os.WriteFile(filepath.Join(l.path, "keep"), []byte("recovery data"), 0o600); err != nil {
		l.t.Fatal(err)
	}
}

func (l *populatedBackupLock) Unlock() {}

func TestBackupLockReleaseFailureRequiresRecovery(t *testing.T) {
	repo, source := testRepository(t), testProject(t, "project")
	store := storeFor(t, repo, source)
	path := filepath.Join(repo, ".git", "fir-backup.lock")
	err := store.Snapshot(context.Background(), &populatedBackupLock{t: t, path: path})
	if !errors.Is(err, ErrRecoveryRequired) || !strings.Contains(err.Error(), "release backup lock") {
		t.Fatalf("lock release failure did not require recovery: %v", err)
	}
	data, readErr := os.ReadFile(filepath.Join(path, "keep"))
	if readErr != nil || string(data) != "recovery data" {
		t.Fatalf("lock contents changed: %q, %v", data, readErr)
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
