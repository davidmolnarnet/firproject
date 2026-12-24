package content

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProjectLockExcludesAnotherServer(t *testing.T) {
	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	lock, err := AcquireProjectLock(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateProject(root); err != nil {
		t.Fatalf("locked project is invalid: %v", err)
	}
	if _, err := AcquireProjectLock(root); err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("second lock was not rejected: %v", err)
	}
	parentAlias := filepath.Join(t.TempDir(), "parent")
	if err := os.Symlink(filepath.Dir(root), parentAlias); err == nil {
		alias := filepath.Join(parentAlias, filepath.Base(root))
		if _, err := AcquireProjectLock(alias); err == nil || !strings.Contains(err.Error(), "already in use") {
			t.Fatalf("parent alias bypassed lock: %v", err)
		}
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := AcquireProjectLock(root)
	if err != nil {
		t.Fatalf("could not reacquire released lock: %v", err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestProjectLockAfterUncleanProcessExit(t *testing.T) {
	args := os.Args
	if len(args) >= 3 && args[len(args)-2] == "--fir-lock-helper" {
		root := args[len(args)-1]
		lock, err := AcquireProjectLock(root)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".fir-edit-pending"), []byte("unpublished"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Fprintln(os.Stdout, "locked"); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadAll(os.Stdin); err != nil {
			t.Fatal(err)
		}
		_ = lock
		os.Exit(0)
	}

	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestProjectLockAfterUncleanProcessExit$", "--", "--fir-lock-helper", root)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	t.Cleanup(func() {
		if !waited {
			cancel()
			_ = cmd.Wait()
		}
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || line != "locked\n" {
		t.Fatalf("child did not acquire the lock: %q, %v", line, err)
	}
	if _, err := AcquireProjectLock(root); !errors.Is(err, os.ErrExist) {
		t.Fatalf("another process acquired the live lock: %v", err)
	}
	if err := stdin.Close(); err != nil {
		t.Fatal(err)
	}
	err = cmd.Wait()
	waited = true
	if err != nil {
		t.Fatalf("child exit: %v; stderr: %s", err, stderr.String())
	}
	if _, err := AcquireProjectLock(root); !errors.Is(err, os.ErrExist) {
		t.Fatalf("orphaned lock did not block restart: %v", err)
	}
	inspection, err := InspectRecovery(root)
	if err != nil || !inspection.LockPresent || len(inspection.Stages) != 1 || inspection.Stages[0] != ".fir-edit-pending" {
		t.Fatalf("recovery inspection = %+v, %v", inspection, err)
	}
	if err := ValidateProject(root); !errors.Is(err, ErrWriteRecoveryRequired) {
		t.Fatalf("interrupted write was not rejected: %v", err)
	}
	preserved := filepath.Join(t.TempDir(), "pending")
	if err := os.Rename(filepath.Join(root, ".fir-edit-pending"), preserved); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, ProjectLockName)); err != nil {
		t.Fatal(err)
	}
	if err := ValidateProject(root); err != nil {
		t.Fatalf("project invalid after recovery: %v", err)
	}
	data, err := os.ReadFile(preserved)
	if err != nil || string(data) != "unpublished" {
		t.Fatalf("recovery data changed: %q, %v", data, err)
	}
	lock, err := AcquireProjectLock(root)
	if err != nil {
		t.Fatalf("could not lock recovered project: %v", err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestProjectLockSyncFailurePreservesLock(t *testing.T) {
	root := t.TempDir()
	syncErr := errors.New("directory sync failed")
	lock, err := acquireProjectLockWithSync(root, func(*os.Root, string) error { return syncErr })
	if lock != nil || !errors.Is(err, ErrWriteRecoveryRequired) || !errors.Is(err, syncErr) {
		t.Fatalf("lock sync failure not reported: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, ProjectLockName)); err != nil {
		t.Fatalf("uncertain lock was removed: %v", err)
	}
	if _, err := AcquireProjectLock(root); !errors.Is(err, os.ErrExist) {
		t.Fatalf("uncertain lock did not block another server: %v", err)
	}
}

func TestProjectLockRejectsReplacementDuringSync(t *testing.T) {
	root := t.TempDir()
	lock, err := acquireProjectLockWithSync(root, func(dir *os.Root, _ string) error {
		if err := dir.Rename(ProjectLockName, "original-lock"); err != nil {
			return err
		}
		return dir.Mkdir(ProjectLockName, 0o700)
	})
	if lock != nil || !errors.Is(err, ErrWriteRecoveryRequired) || !strings.Contains(err.Error(), "replaced") {
		t.Fatalf("replaced lock was accepted: %v", err)
	}
	for _, name := range []string{ProjectLockName, "original-lock"} {
		if _, err := os.Lstat(filepath.Join(root, name)); err != nil {
			t.Errorf("%s was removed: %v", name, err)
		}
	}
}

func TestProjectLockPreserveAndReleaseSyncFailure(t *testing.T) {
	t.Run("preserve", func(t *testing.T) {
		root := t.TempDir()
		lock, err := AcquireProjectLock(root)
		if err != nil {
			t.Fatal(err)
		}
		if err := lock.Preserve(); err != nil {
			t.Fatal(err)
		}
		if err := lock.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := AcquireProjectLock(root); !errors.Is(err, os.ErrExist) {
			t.Fatalf("preserved lock did not block another server: %v", err)
		}
	})
	t.Run("release sync failure", func(t *testing.T) {
		root := t.TempDir()
		syncErr := errors.New("directory sync failed")
		calls := 0
		lock, err := acquireProjectLockWithSync(root, func(*os.Root, string) error {
			calls++
			if calls == 2 {
				return syncErr
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := lock.Close(); !errors.Is(err, syncErr) || !strings.Contains(err.Error(), "lock was removed") {
			t.Fatalf("lock release sync failure was not reported: %v", err)
		}
		if _, err := os.Lstat(filepath.Join(root, ProjectLockName)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("released lock still exists: %v", err)
		}
	})
}

func TestProjectLockRejectsUnexpectedContents(t *testing.T) {
	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	lock, err := AcquireProjectLock(root)
	if err != nil {
		t.Fatal(err)
	}
	extra := filepath.Join(root, ProjectLockName, "unexpected")
	if err := os.WriteFile(extra, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ValidateProject(root); err == nil || !strings.Contains(err.Error(), "empty directory") {
		t.Fatalf("non-empty lock accepted: %v", err)
	}
	if err := lock.Close(); err == nil {
		t.Fatal("non-empty lock removal succeeded")
	}
	data, err := os.ReadFile(extra)
	if err != nil || string(data) != "keep" {
		t.Fatalf("unexpected contents were removed or changed: %q, %v", data, err)
	}
	if _, err := AcquireProjectLock(root); !errors.Is(err, os.ErrExist) {
		t.Fatalf("existing lock was not preserved: %v", err)
	}
}

func TestProjectLockRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	lockPath := filepath.Join(root, ProjectLockName)
	if err := os.Symlink(t.TempDir(), lockPath); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := AcquireProjectLock(root); !errors.Is(err, os.ErrExist) {
		t.Fatalf("symlink lock was accepted: %v", err)
	}
	if err := ValidateProject(root); err == nil {
		t.Fatal("symlink lock passed validation")
	}
}

func TestProjectRootSymlinkRejectedWithTrailingComponents(t *testing.T) {
	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	alias := filepath.Join(t.TempDir(), "project")
	if err := os.Symlink(root, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	separator := string(os.PathSeparator)
	for _, path := range []string{alias, alias + separator, alias + separator + "."} {
		if err := ValidateProject(path); err == nil {
			t.Errorf("symlinked project root accepted for validation: %q", path)
		}
		lock, err := AcquireProjectLock(path)
		if err == nil {
			_ = lock.Close()
			t.Errorf("symlinked project root accepted for locking: %q", path)
		}
		if _, err := os.Lstat(filepath.Join(root, ProjectLockName)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("lock created through rejected alias: %v", err)
		}
	}
	if err := ValidateProject(root + separator); err != nil {
		t.Fatalf("real project with trailing separator rejected: %v", err)
	}
	lock, err := AcquireProjectLock(root + separator)
	if err != nil {
		t.Fatalf("real project with trailing separator could not be locked: %v", err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestProjectPathRejectsChangedResolutionAfterCleaning(t *testing.T) {
	base := t.TempDir()
	parent := filepath.Join(base, "parent")
	other := filepath.Join(base, "other")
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
	cleanProject := filepath.Join(parent, "project")
	actualProject := filepath.Join(other, "project")
	writeObject(t, cleanProject, "project.md", "project", "clean")
	writeObject(t, actualProject, "project.md", "project", "actual")
	ambiguous := link + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "project"
	for _, path := range []string{ambiguous, ambiguous + string(os.PathSeparator)} {
		if err := ValidateProject(path); err == nil {
			t.Errorf("validation accepted ambiguous project path %q", path)
		}
		lock, err := AcquireProjectLock(path)
		if err == nil {
			_ = lock.Close()
			t.Errorf("locking accepted ambiguous project path %q", path)
		}
		if _, err := InspectRecovery(path); err == nil {
			t.Errorf("recovery inspection accepted ambiguous project path %q", path)
		}
	}
	for _, path := range []string{cleanProject, actualProject} {
		if _, err := os.Lstat(filepath.Join(path, ProjectLockName)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("lock created in %q: %v", path, err)
		}
	}
	aliasProject := filepath.Join(parent, "alias")
	writeObject(t, aliasProject, "project.md", "project", "alias")
	if err := os.Symlink(aliasProject, filepath.Join(other, "alias")); err != nil {
		t.Fatal(err)
	}
	aliasPath := link + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "alias"
	for _, path := range []string{aliasPath, aliasPath + string(os.PathSeparator), aliasPath + string(os.PathSeparator) + "."} {
		if err := ValidateProject(path); err == nil {
			t.Errorf("symlinked actual project root was accepted: %q", path)
		}
		lock, err := AcquireProjectLock(path)
		if err == nil {
			_ = lock.Close()
			t.Errorf("symlinked actual project root was locked: %q", path)
		}
		if _, err := InspectRecovery(path); err == nil {
			t.Errorf("symlinked actual project root was inspected: %q", path)
		}
	}
	missing := link + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "missing"
	writeObject(t, filepath.Join(parent, "missing"), "project.md", "project", "missing")
	if err := ValidateProject(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing original path was not rejected: %v", err)
	}
	ordinary := filepath.Join(parent, "unused") + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "project"
	if err := os.Mkdir(filepath.Join(parent, "unused"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := ValidateProject(ordinary); err != nil {
		t.Fatalf("ordinary parent traversal rejected: %v", err)
	}
	lock, err := AcquireProjectLock(ordinary)
	if err != nil {
		t.Fatalf("ordinary parent traversal could not be locked: %v", err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestProjectLockClosePreservesReplacement(t *testing.T) {
	for _, kind := range []string{"file", "symlink", "directory"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			lock, err := AcquireProjectLock(root)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = lock.Close() })
			path := filepath.Join(root, ProjectLockName)
			if err := os.Rename(path, path+"-original"); err != nil {
				t.Fatal(err)
			}
			if kind == "file" {
				err = os.WriteFile(path, []byte("keep"), 0o600)
			} else if kind == "symlink" {
				err = os.Symlink(path+"-original", path)
				if err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			} else {
				err = os.Mkdir(path, 0o700)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := lock.Close(); err == nil {
				t.Fatal("replaced lock was accepted")
			}
			info, err := os.Lstat(path)
			if err != nil {
				t.Fatalf("replacement was removed: %v", err)
			}
			if kind == "file" && !info.Mode().IsRegular() ||
				kind == "symlink" && info.Mode()&os.ModeSymlink == 0 ||
				kind == "directory" && !info.IsDir() {
				t.Fatalf("replacement changed type: %v", info.Mode())
			}
			if kind == "file" {
				data, err := os.ReadFile(path)
				if err != nil || string(data) != "keep" {
					t.Fatalf("replacement contents changed: %q, %v", data, err)
				}
			}
		})
	}
}
