package content

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAttachmentRoundTrip(t *testing.T) {
	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	list := filepath.Join(root, "lists", "todo")
	writeObject(t, list, "list.md", "list", "todo")
	task := filepath.Join(list, "tasks", "task")
	writeObject(t, task, "task.md", "task", "task")
	payload := []byte{0, 1, 2, 255}
	id, err := AddAttachment(root, "task", "résumé.pdf", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateProject(root); err != nil {
		t.Fatal(err)
	}
	file, name, size, err := OpenAttachment(root, id)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	got, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	if name != "résumé.pdf" || size != int64(len(payload)) || !bytes.Equal(got, payload) {
		t.Fatalf("got name=%q size=%d data=%v", name, size, got)
	}
	if _, _, _, err := OpenAttachment(root, "task"); !errors.Is(err, ErrItemNotFound) {
		t.Fatalf("non-attachment opened: %v", err)
	}
}

func TestAttachmentLimitsAndCleanup(t *testing.T) {
	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	tooLarge := bytes.NewReader(make([]byte, MaxAttachmentSize+1))
	if _, err := AddAttachment(root, "project", "large.bin", tooLarge); !errors.Is(err, ErrAttachmentTooLarge) {
		t.Fatalf("oversized attachment: %v", err)
	}
	if err := ValidateProject(root); err != nil {
		t.Fatalf("project invalid after failed upload: %v", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".fir-upload-") {
			t.Fatalf("staging directory remains after failed upload: %s", entry.Name())
		}
	}
	id, err := AddAttachment(root, "project", "maximum.bin", bytes.NewReader(make([]byte, MaxAttachmentSize)))
	if err != nil {
		t.Fatalf("exactly 10 MiB rejected: %v", err)
	}
	file, _, size, err := OpenAttachment(root, id)
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	if size != MaxAttachmentSize {
		t.Fatalf("got %d bytes, want %d", size, MaxAttachmentSize)
	}
}

func TestAttachmentRejectsInvalidInputs(t *testing.T) {
	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	for _, name := range []string{"", "../secret", `..\secret`, "bad\nname", " file ", strings.Repeat("x", 256)} {
		if _, err := AddAttachment(root, "project", name, strings.NewReader("data")); !errors.Is(err, ErrInvalidFilename) {
			t.Errorf("filename %q: %v", name, err)
		}
	}
	if _, err := AddAttachment(root, "missing", "file.txt", strings.NewReader("data")); !errors.Is(err, ErrItemNotFound) {
		t.Fatalf("missing owner: %v", err)
	}
}

func TestAttachmentRejectsSymlinkData(t *testing.T) {
	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	id, err := AddAttachment(root, "project", "file.txt", strings.NewReader("data"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "attachments", id, "data")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "project.md"), path); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := ValidateProject(root); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("symlink accepted: %v", err)
	}
}
