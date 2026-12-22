package backup

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestSnapshotPreservesBytesDespiteIgnoreAndLineEndingConfig(t *testing.T) {
	repo, source := testRepository(t), testProject(t, "project")
	path := filepath.Join(source, "project.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.ReplaceAll(data, []byte("\n"), []byte("\r\n"))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "config", "core.autocrlf", "true")
	if err := os.WriteFile(filepath.Join(repo, ".git", "info", "exclude"), []byte("*\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot(t, storeFor(t, repo, source))
	actual, err := runGit(context.Background(), repo, "show", "HEAD:projects/project/project.md")
	if err != nil || actual != string(data) {
		t.Fatal("snapshot ignored content or changed its original bytes")
	}
	if err := os.WriteFile(filepath.Join(repo, "projects", ".gitattributes"), []byte("* text\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (&Store{directory: repo, source: source, id: "project"}).Snapshot(context.Background(), new(sync.Mutex)); err == nil {
		t.Fatal("parent-directory Git attributes were accepted")
	}
}

func TestGitOutputIsBounded(t *testing.T) {
	var output gitOutput
	if _, err := io.Copy(&output, strings.NewReader(strings.Repeat("x", 4<<20))); err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(&output, strings.NewReader("overflow")); err == nil {
		t.Fatal("unbounded Git output accepted")
	}
	if output.buffer.Len() != 4<<20 {
		t.Fatal("output limit exceeded")
	}
}
