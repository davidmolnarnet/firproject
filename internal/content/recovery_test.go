package content

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestInspectRecoveryFindsStagesWithoutChangingFiles(t *testing.T) {
	root := t.TempDir()
	stage := filepath.Join(root, ".fir-create-item")
	if err := os.Mkdir(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(stage, "data")
	if err := os.WriteFile(data, []byte("unpublished"), 0o600); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "tasks", "item", "time", "timer")
	if err := os.MkdirAll(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	edit := filepath.Join(nested, ".fir-edit-timer")
	if err := os.WriteFile(edit, []byte("pending timer"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, ProjectLockName), 0o700); err != nil {
		t.Fatal(err)
	}
	result, err := InspectRecovery(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{".fir-create-item", "tasks/item/time/timer/.fir-edit-timer"}
	if !result.LockPresent || !reflect.DeepEqual(result.Stages, want) {
		t.Fatalf("inspection = %+v, want lock and %v", result, want)
	}
	for path, expected := range map[string]string{data: "unpublished", edit: "pending timer"} {
		actual, err := os.ReadFile(path)
		if err != nil || string(actual) != expected {
			t.Fatalf("inspection changed %s: %q, %v", path, actual, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(root, ProjectLockName)); err != nil {
		t.Fatalf("inspection removed the lock: %v", err)
	}
}

func TestInspectRecoveryDoesNotFollowSymlinks(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, ".fir-edit-outside"), []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "external")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(root, ProjectLockName)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, ".fir-edit-linked")); err != nil {
		t.Fatal(err)
	}
	result, err := InspectRecovery(root)
	if err != nil {
		t.Fatal(err)
	}
	if !result.LockPresent || !reflect.DeepEqual(result.Stages, []string{".fir-edit-linked"}) {
		t.Fatalf("inspection followed a symlink or missed the lock: %+v", result)
	}
	alias := filepath.Join(t.TempDir(), "project")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{alias, alias + string(os.PathSeparator)} {
		if _, err := InspectRecovery(path); err == nil {
			t.Fatal("symlinked project root was accepted")
		}
	}
}
