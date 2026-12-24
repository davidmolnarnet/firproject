package content

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

type testDocumentReader struct {
	io.Reader
	closeErr error
	closed   bool
}

func (r *testDocumentReader) Close() error {
	r.closed = true
	return r.closeErr
}

func TestReadDocumentReportsReadAndCloseErrors(t *testing.T) {
	readErr := errors.New("read failed")
	closeErr := errors.New("close failed")
	for _, tc := range []struct {
		name      string
		reader    io.Reader
		closeErr  error
		want      []error
		oversized bool
	}{
		{"success", strings.NewReader("content"), nil, nil, false},
		{"close failure", strings.NewReader("content"), closeErr, []error{closeErr}, false},
		{"read and close failure", iotest.ErrReader(readErr), closeErr, []error{readErr, closeErr}, false},
		{"oversized and close failure", strings.NewReader(strings.Repeat("x", maxDocumentSize+1)), closeErr, []error{closeErr}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := &testDocumentReader{Reader: tc.reader, closeErr: tc.closeErr}
			data, err := readAndCloseDocument(reader)
			if !reader.closed {
				t.Fatal("document was not closed")
			}
			for _, want := range tc.want {
				if !errors.Is(err, want) {
					t.Errorf("error %v does not include %v", err, want)
				}
			}
			if tc.oversized && (err == nil || !strings.Contains(err.Error(), "document exceeds")) {
				t.Fatalf("document size error was not reported: %v", err)
			}
			if len(tc.want) == 0 && !tc.oversized && (err != nil || string(data) != "content") {
				t.Fatalf("document = %q, %v", data, err)
			}
			if err != nil && data != nil {
				t.Fatal("failed read returned document data")
			}
		})
	}
}

func writeObject(t *testing.T, dir, file, kind, id string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	text := "---\ntype: " + kind + "\nid: " + id + "\ntitle: Example\n---\n\nDescription\n"
	if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestValidNestedProject(t *testing.T) {
	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	epic := filepath.Join(root, "epics", "epic")
	writeObject(t, epic, "epic.md", "epic", "epic")
	feature := filepath.Join(epic, "features", "feature")
	writeObject(t, feature, "feature.md", "feature", "feature")
	task := filepath.Join(feature, "tasks", "task")
	writeObject(t, task, "task.md", "task", "task")
	subtask := filepath.Join(task, "tasks", "subtask")
	writeObject(t, subtask, "task.md", "task", "subtask")
	writeObject(t, filepath.Join(subtask, "tasks", "deep"), "task.md", "task", "deep")
	if err := ValidateProject(root); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyTaskListIsRejectedWithoutChangingData(t *testing.T) {
	for _, parentType := range []string{"project", "epic", "feature"} {
		t.Run(parentType, func(t *testing.T) {
			root := t.TempDir()
			writeObject(t, root, "project.md", "project", "project")
			parent := root
			if parentType != "project" {
				parent = filepath.Join(root, "epics", "epic")
				writeObject(t, parent, "epic.md", "epic", "epic")
			}
			if parentType == "feature" {
				parent = filepath.Join(parent, "features", "feature")
				writeObject(t, parent, "feature.md", "feature", "feature")
			}
			list := filepath.Join(parent, "lists", "old")
			writeObject(t, list, "list.md", "list", "old")
			task := filepath.Join(list, "tasks", "task")
			writeObject(t, task, "task.md", "task", "task")
			paths := []string{filepath.Join(list, "list.md"), filepath.Join(task, "task.md")}
			before := make([][]byte, len(paths))
			for i, path := range paths {
				var err error
				before[i], err = os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
			}
			for _, operation := range []func() error{
				func() error { return ValidateProject(root) },
				func() error { _, err := AddComment(root, "project", "user", "new"); return err },
			} {
				if err := operation(); err == nil || !strings.Contains(err.Error(), "legacy Task List") {
					t.Fatalf("legacy data was not explicitly rejected: %v", err)
				}
			}
			for i, path := range paths {
				after, err := os.ReadFile(path)
				if err != nil || string(after) != string(before[i]) {
					t.Fatalf("legacy file changed: %q, %v", path, err)
				}
			}
		})
	}
}

func TestInvalidProject(t *testing.T) {
	tests := []struct {
		name string
		edit func(*testing.T, string)
		want string
	}{
		{"duplicate ID", func(t *testing.T, root string) {
			writeObject(t, filepath.Join(root, "tasks", "project"), "task.md", "task", "project")
		}, "duplicate id"},
		{"wrong nesting", func(t *testing.T, root string) {
			writeObject(t, filepath.Join(root, "tasks", "task", "features", "feature"), "feature.md", "feature", "feature")
			writeObject(t, filepath.Join(root, "tasks", "task"), "task.md", "task", "task")
		}, "unexpected file or directory"},
		{"wrong directory", func(t *testing.T, root string) {
			writeObject(t, filepath.Join(root, "tasks", "other"), "task.md", "task", "task")
		}, "directory name must match"},
		{"unknown metadata", func(t *testing.T, root string) {
			text := "---\ntype: project\nid: project\ntitle: Example\nunknown: value\n---\n"
			if err := os.WriteFile(filepath.Join(root, "project.md"), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "invalid metadata"},
		{"unclosed metadata", func(t *testing.T, root string) {
			if err := os.WriteFile(filepath.Join(root, "project.md"), []byte("---\ntype: project\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "missing closing"},
		{"unexpected file", func(t *testing.T, root string) {
			if err := os.WriteFile(filepath.Join(root, "extra.md"), []byte("extra"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "unexpected file"},
		{"symlink", func(t *testing.T, root string) {
			if err := os.Symlink(root, filepath.Join(root, "lists")); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
		}, "unexpected file or directory"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeObject(t, root, "project.md", "project", "project")
			tc.edit(t, root)
			err := ValidateProject(root)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want error containing %q", err, tc.want)
			}
		})
	}
}

func TestFrontMatterLineEndings(t *testing.T) {
	tests := []struct {
		name string
		data string
	}{
		{"CRLF", "---\r\ntype: project\r\nid: project\r\ntitle: Project\r\n---\r\n"},
		{"no trailing newline", "---\ntype: project\nid: project\ntitle: Project\n---"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "project.md"), []byte(tc.data), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := ValidateProject(root); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestLoadProjectReadsHierarchyAndPreservesBody(t *testing.T) {
	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	task := filepath.Join(root, "tasks", "write-guide")
	if err := os.MkdirAll(task, 0o755); err != nil {
		t.Fatal(err)
	}
	text := "---\r\ntype: task\r\nid: write-guide\r\ntitle: Guide\r\nstart: 2028-02-29\r\ndue: 2028-03-01\r\nassignees:\r\n  - alice\r\n---\r\n\r\n# Guide\r\n"
	if err := os.WriteFile(filepath.Join(task, "task.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	project, err := LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if project.ID != "project" || len(project.Children) != 1 {
		t.Fatalf("unexpected hierarchy: %+v", project)
	}
	got := project.Children[0]
	if got.ID != "write-guide" || got.Start != "2028-02-29" || got.Due != "2028-03-01" ||
		len(got.Assignees) != 1 || got.Assignees[0] != "alice" || got.Description != "\r\n# Guide\r\n" {
		t.Fatalf("unexpected task: %+v", got)
	}
}

func TestDateValidation(t *testing.T) {
	tests := []struct {
		name, kind, start, due, want string
	}{
		{"valid task dates", "task", "2028-02-29", "2028-02-29", ""},
		{"invalid leap day", "task", "2027-02-29", "", "valid YYYY-MM-DD"},
		{"invalid format", "task", "", "2028-2-01", "valid YYYY-MM-DD"},
		{"reversed dates", "task", "2028-03-02", "2028-03-01", "must not precede"},
		{"project date", "project", "", "2028-03-01", "only supported on tasks, milestones and events"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateFields(Metadata{Type: tc.kind, Start: tc.start, Due: tc.due})
			if tc.want == "" && err != nil {
				t.Fatal(err)
			}
			if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("got %v, want error containing %q", err, tc.want)
			}
		})
	}
}

func TestMilestonesEventsAndComments(t *testing.T) {
	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	documents := map[string]string{
		"milestones/release/milestone.md": "---\ntype: milestone\nid: release\ntitle: Release\ndue: 2028-03-01\n---\n",
		"events/planning/event.md":        "---\ntype: event\nid: planning\ntitle: Planning\nstart: 2028-02-29T10:00:00+01:00\nend: 2028-02-29T11:00:00+01:00\n---\n",
		"comments/note/comment.md":        "---\ntype: comment\nid: note\nauthor: alice\ncreated: 2028-02-29T09:00:00Z\n---\n\nWelcome!\n",
	}
	for name, data := range documents {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	project, err := LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(project.Children) != 3 {
		t.Fatalf("got %d children, want 3", len(project.Children))
	}
	byType := make(map[string]Document)
	for _, child := range project.Children {
		byType[child.Type] = child
	}
	if byType["milestone"].Due != "2028-03-01" ||
		byType["event"].Start != "2028-02-29T10:00:00+01:00" ||
		byType["comment"].Author != "alice" || byType["comment"].Description != "\nWelcome!\n" {
		t.Fatalf("unexpected content: %+v", byType)
	}
}

func TestSpecialMetadataValidation(t *testing.T) {
	tests := []struct {
		name string
		meta Metadata
		want string
	}{
		{"missing milestone date", Metadata{Type: "milestone"}, "due must be"},
		{"missing event start", Metadata{Type: "event", End: "2028-03-01T10:00:00Z"}, "event start"},
		{"missing event end", Metadata{Type: "event", Start: "2028-03-01T10:00:00Z"}, "event end"},
		{"event reversed across zones", Metadata{Type: "event", Start: "2028-03-01T10:00:00Z", End: "2028-03-01T11:00:00+02:00"}, "end must be after"},
		{"event same instant", Metadata{Type: "event", Start: "2028-03-01T10:00:00Z", End: "2028-03-01T11:00:00+01:00"}, "end must be after"},
		{"missing author", Metadata{Type: "comment", Created: "2028-03-01T10:00:00Z"}, "author"},
		{"invalid timestamp", Metadata{Type: "comment", Author: "alice", Created: "2028-03-01"}, "created"},
		{"unexpected author", Metadata{Type: "task", Author: "alice"}, "only supported on comments"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateFields(tc.meta)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want error containing %q", err, tc.want)
			}
		})
	}
}

func TestRejectEmptyComment(t *testing.T) {
	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	dir := filepath.Join(root, "comments", "note")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	data := "---\ntype: comment\nid: note\nauthor: alice\ncreated: 2028-03-01T10:00:00Z\n---\n \n"
	if err := os.WriteFile(filepath.Join(dir, "comment.md"), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ValidateProject(root); err == nil || !strings.Contains(err.Error(), "comment must not be empty") {
		t.Fatalf("got %v, want empty comment error", err)
	}
}

func TestLoadProjectReadsExternalChanges(t *testing.T) {
	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	first, err := LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	updated := "---\ntype: project\nid: project\ntitle: Updated\n---\n\nUpdated description\n"
	if err := os.WriteFile(filepath.Join(root, "project.md"), []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
	second, err := LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if first.Title != "Example" || second.Title != "Updated" || second.Description != "\nUpdated description\n" {
		t.Fatalf("unexpected results: first=%+v second=%+v", first, second)
	}
}

func TestRejectInvalidUTF8(t *testing.T) {
	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	path := filepath.Join(root, "project.md")
	if err := os.WriteFile(path, append([]byte("---\ntype: project\nid: project\ntitle: Project\n---\n"), 0xff), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ValidateProject(root); err == nil || !strings.Contains(err.Error(), "valid UTF-8") {
		t.Fatalf("got %v, want invalid UTF-8 error", err)
	}
}
