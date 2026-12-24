//go:build unix

package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSyncDirectory(t *testing.T) {
	path := t.TempDir()
	if err := os.WriteFile(filepath.Join(path, "file"), []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := SyncDirectory(root, "."); err != nil {
		t.Fatalf("sync directory: %v", err)
	}
	if err := SyncDirectory(root, "file"); err == nil {
		t.Fatal("regular file was accepted as a directory")
	}
}
