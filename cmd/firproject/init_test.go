package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/davidmolnarnet/firproject/internal/content"
)

func TestInitCommandCreatesProjectWithoutOverwrite(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", root, "project", "My project"}, &stdout, &stderr); code != 0 {
		t.Fatalf("init exit %d: %s", code, stderr.String())
	}
	if err := content.ValidateProject(root); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(root, "project.md"))
	if err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"init", root, "other", "Other"}, &stdout, &stderr); code != 1 {
		t.Fatalf("existing directory: got exit %d", code)
	}
	after, err := os.ReadFile(filepath.Join(root, "project.md"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("existing project changed: %v", err)
	}
}
