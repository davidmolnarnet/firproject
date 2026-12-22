package content

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestUpdateTextPreservesOtherContent(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "project.md")
	original := "---\r\ntype: project\r\nid: project\r\ntitle: Project # keep\r\nstatus: custom\r\npriority: high\r\nseverity: major\r\nplanned_start: 2028-03-01\r\nplanned_finish: 2028-03-02\r\nassignees:\r\n  - alice\r\n---\r\n\r\nOld body\r\n"
	if err := os.WriteFile(path, []byte(original), 0o640); err != nil {
		t.Fatal(err)
	}
	commentID, err := AddComment(root, "project", "preview", "Keep this comment")
	if err != nil {
		t.Fatal(err)
	}
	attachmentID, err := AddAttachment(root, "project", "file.txt", strings.NewReader("Keep these bytes"))
	if err != nil {
		t.Fatal(err)
	}
	before, version, err := ReadPlanning(root, "project")
	if err != nil {
		t.Fatal(err)
	}
	description := "\r\n# Updated\r\n---\r\ntype: not-metadata\r\n"
	if err := UpdateText(root, "project", version, "  New: \"title\"  ", description); err != nil {
		t.Fatal(err)
	}
	after, newVersion, err := ReadPlanning(root, "project")
	if err != nil {
		t.Fatal(err)
	}
	expected := before.Metadata
	expected.Title = "New: \"title\""
	if !reflect.DeepEqual(after.Metadata, expected) || after.Description != description ||
		!reflect.DeepEqual(after.Children, before.Children) || newVersion == version {
		t.Fatalf("unexpected edited item: %+v", after)
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(data, []byte("# keep")) {
		t.Fatalf("YAML comment lost: %v", err)
	}
	for _, id := range []string{commentID, attachmentID} {
		if err := UpdateText(root, id, newVersion, "No", "No"); !errors.Is(err, ErrItemNotFound) {
			t.Errorf("non-work item accepted: %v", err)
		}
	}
	if err := UpdateText(root, "project", version, "Stale", "Stale"); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale edit accepted: %v", err)
	}
	if err := UpdatePlanning(root, "project", newVersion, PlanningFields{Status: "done"}); err != nil {
		t.Fatal(err)
	}
	updated, _, err := ReadPlanning(root, "project")
	if err != nil || updated.Description != description || updated.Title != expected.Title {
		t.Fatalf("planning edit changed text: %+v %v", updated, err)
	}
}

func TestUpdateTextValidationAndEmptyBody(t *testing.T) {
	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	item, version, err := ReadPlanning(root, "project")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ title, body string }{
		{" \n", "Body"}, {strings.Repeat("x", MaxTitleRunes+1), "Body"},
		{"Title", strings.Repeat("x", MaxDescriptionBytes+1)}, {"Title", string([]byte{0xff})},
		{string([]byte{0xff}), "Body"},
	} {
		if err := UpdateText(root, "project", version, tc.title, tc.body); !errors.Is(err, ErrInvalidItem) {
			t.Fatalf("invalid text accepted: %v", err)
		}
	}
	unchanged, current, err := ReadPlanning(root, "project")
	if err != nil || current != version || unchanged.Description != item.Description {
		t.Fatalf("failed edit changed file: %v", err)
	}
	if err := UpdateText(root, "project", version, "Title", ""); err != nil {
		t.Fatal(err)
	}
	cleared, _, err := ReadPlanning(root, "project")
	if err != nil || cleared.Description != "" {
		t.Fatalf("description not cleared: %+v %v", cleared, err)
	}
}
