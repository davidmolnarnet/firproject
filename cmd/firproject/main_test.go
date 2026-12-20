package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
