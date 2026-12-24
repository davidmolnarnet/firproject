package content

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitAndCreateHierarchy(t *testing.T) {
	root := filepath.Join(t.TempDir(), "my-project")
	if err := InitProject(root, "my-project", "My project"); err != nil {
		t.Fatal(err)
	}
	parent := "my-project"
	for _, step := range []struct {
		kind  string
		title string
	}{
		{"epic", "Epic"},
		{"feature", "Feature"},
		{"task", "Task"},
		{"task", "Nested task"},
		{"task", "Deep nested task"},
	} {
		id, err := CreateItem(root, parent, NewItem{Type: step.kind, Title: step.title, Description: "Description"})
		if err != nil {
			t.Fatalf("create %s: %v", step.kind, err)
		}
		parent = id
	}
	project, err := LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	item := findByID(&project, parent)
	if item == nil || item.Title != "Deep nested task" || item.Status != "open" || item.Description != "\nDescription\n" {
		t.Fatalf("unexpected nested task: %+v", item)
	}
	if _, err := CreateItem(root, "my-project", NewItem{Type: "milestone", Title: "Release", Due: "2028-03-01"}); err != nil {
		t.Fatalf("create milestone: %v", err)
	}
	if _, err := CreateItem(root, "my-project", NewItem{Type: "event", Title: "Meeting", Start: "2028-03-01T10:00:00Z", End: "2028-03-01T11:00:00Z"}); err != nil {
		t.Fatalf("create event: %v", err)
	}
	if err := ValidateProject(root); err != nil {
		t.Fatal(err)
	}
}

func TestInitDoesNotOverwriteExistingDirectory(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "project.md")
	if err := os.WriteFile(path, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := InitProject(root, "project", "Project"); err == nil {
		t.Fatal("existing directory accepted")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "existing" {
		t.Fatalf("existing file changed: %q, %v", data, err)
	}
	if err := InitProject(filepath.Join(root, "bad"), "../bad", "Bad"); !errors.Is(err, ErrInvalidItem) {
		t.Fatalf("invalid project id: %v", err)
	}
}

func TestInitProjectDirectorySyncFailuresPreserveProject(t *testing.T) {
	for _, failCall := range []int{1, 2} {
		t.Run(map[int]string{1: "project directory", 2: "parent directory"}[failCall], func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "project")
			syncErr := errors.New("directory sync failed")
			calls := 0
			err := initProjectWithSync(path, "project", "Project", func(_ *os.Root, name string) error {
				if name != "." {
					t.Errorf("unexpected directory sync: %q", name)
				}
				calls++
				if calls == failCall {
					return syncErr
				}
				return nil
			})
			if !errors.Is(err, ErrWriteRecoveryRequired) || !errors.Is(err, syncErr) || calls != 2 {
				t.Fatalf("unexpected sync result: calls %d, error %v", calls, err)
			}
			project, err := LoadProject(path)
			if err != nil || project.ID != "project" || project.Title != "Project" {
				t.Fatalf("created project was not preserved: %+v, %v", project, err)
			}
		})
	}
}

func TestInitProjectSyncsActualSymlinkParent(t *testing.T) {
	base := t.TempDir()
	actualParent := filepath.Join(base, "actual")
	inside := filepath.Join(actualParent, "inside")
	if err := os.MkdirAll(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(inside, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	path := link + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "project" + string(os.PathSeparator)
	actualProject := filepath.Join(actualParent, "project")
	var synced []os.FileInfo
	err := initProjectWithSync(path, "project", "Project", func(root *os.Root, name string) error {
		info, err := root.Stat(name)
		if err == nil {
			synced = append(synced, info)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	projectInfo, projectErr := os.Stat(actualProject)
	parentInfo, parentErr := os.Stat(actualParent)
	if projectErr != nil || parentErr != nil || len(synced) != 2 ||
		!os.SameFile(synced[0], projectInfo) || !os.SameFile(synced[1], parentInfo) {
		t.Fatalf("synced wrong directories: project %v, parent %v, syncs %d", projectErr, parentErr, len(synced))
	}
	if _, err := os.Lstat(filepath.Join(base, "project")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lexically cleaned path was used: %v", err)
	}
	if err := ValidateProject(actualProject); err != nil {
		t.Fatalf("created project is invalid: %v", err)
	}
}

func TestRemoveOwnedProjectDirectory(t *testing.T) {
	for _, replacement := range []string{"none", "nonempty", "directory", "file", "symlink"} {
		t.Run(replacement, func(t *testing.T) {
			parent := t.TempDir()
			path := filepath.Join(parent, "project")
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
			owned, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			switch replacement {
			case "nonempty":
				if err := os.WriteFile(filepath.Join(path, "keep"), []byte("keep"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "directory", "file", "symlink":
				if err := os.Rename(path, filepath.Join(parent, "original")); err != nil {
					t.Fatal(err)
				}
				switch replacement {
				case "directory":
					err = os.Mkdir(path, 0o700)
				case "file":
					err = os.WriteFile(path, []byte("keep"), 0o600)
				case "symlink":
					err = os.Symlink(filepath.Join(parent, "original"), path)
					if err != nil {
						t.Skipf("symlinks unavailable: %v", err)
					}
				}
				if err != nil {
					t.Fatal(err)
				}
			}

			err = removeOwnedProjectDirectory(path, owned)
			if replacement == "none" {
				if err != nil {
					t.Fatal(err)
				}
				if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("owned empty directory remains: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("unsafe cleanup succeeded")
			}
			if _, err := os.Lstat(path); err != nil {
				t.Fatalf("remaining entry was removed: %v", err)
			}
			if replacement == "nonempty" {
				data, err := os.ReadFile(filepath.Join(path, "keep"))
				if err != nil || string(data) != "keep" {
					t.Fatalf("remaining content changed: %q, %v", data, err)
				}
			}
		})
	}
}

func TestCleanupFailedProjectDirectory(t *testing.T) {
	for _, tc := range []struct {
		name        string
		nonempty    bool
		syncFailure bool
	}{
		{name: "removed"},
		{name: "sync failure", syncFailure: true},
		{name: "nonempty directory", nonempty: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parentPath := t.TempDir()
			path := filepath.Join(parentPath, "project")
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
			if tc.nonempty {
				if err := os.WriteFile(filepath.Join(path, "keep"), []byte("data"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			info, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			parent, err := os.OpenRoot(parentPath)
			if err != nil {
				t.Fatal(err)
			}
			defer parent.Close()
			syncErr := errors.New("cleanup sync failed")
			calls := 0
			err = cleanupFailedProjectDirectory(path, info, parent, func(got *os.Root, name string) error {
				calls++
				if got != parent || name != "." {
					t.Errorf("synced wrong parent: %q", name)
				}
				if tc.syncFailure {
					return syncErr
				}
				return nil
			})
			if tc.nonempty {
				if !errors.Is(err, ErrWriteRecoveryRequired) || calls != 0 {
					t.Fatalf("nonempty directory cleanup: calls %d, error %v", calls, err)
				}
				data, readErr := os.ReadFile(filepath.Join(path, "keep"))
				if readErr != nil || string(data) != "data" {
					t.Fatalf("remaining content changed: %q, %v", data, readErr)
				}
				return
			}
			if tc.syncFailure {
				if !errors.Is(err, ErrWriteRecoveryRequired) || !errors.Is(err, syncErr) {
					t.Fatalf("cleanup sync failure did not require recovery: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatalf("parent synced %d times, want 1", calls)
			}
			if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("project directory was not removed: %v", err)
			}
		})
	}
}

func TestOptionalHierarchyAndRecursiveTasks(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project")
	if err := InitProject(root, "project", "Project"); err != nil {
		t.Fatal(err)
	}
	create := func(parent, kind, title string) string {
		t.Helper()
		id, err := CreateItem(root, parent, NewItem{Type: kind, Title: title})
		if err != nil {
			t.Fatalf("create %s under %s: %v", kind, parent, err)
		}
		return id
	}
	epic := create("project", "epic", "Epic")
	directFeature := create("project", "feature", "Direct feature")
	epicFeature := create(epic, "feature", "Epic feature")
	for _, parent := range []string{"project", epic, directFeature, epicFeature} {
		task := create(parent, "task", "Task")
		subtask := create(task, "task", "Subtask")
		create(subtask, "task", "Nested subtask")
	}
	if err := ValidateProject(root); err != nil {
		t.Fatalf("new hierarchy is invalid: %v", err)
	}
}

func TestCreateRejectsInvalidItems(t *testing.T) {
	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	tests := []struct {
		name   string
		parent string
		input  NewItem
		want   error
	}{
		{"missing parent", "missing", NewItem{Type: "epic", Title: "Epic"}, ErrItemNotFound},
		{"legacy task list", "project", NewItem{Type: "list", Title: "List"}, ErrInvalidItem},
		{"unknown type", "project", NewItem{Type: "unknown", Title: "Unknown"}, ErrInvalidItem},
		{"empty title", "project", NewItem{Type: "epic", Title: "  "}, ErrInvalidItem},
		{"title too long", "project", NewItem{Type: "epic", Title: strings.Repeat("x", MaxTitleRunes+1)}, ErrInvalidItem},
		{"description too long", "project", NewItem{Type: "epic", Title: "Epic", Description: strings.Repeat("x", MaxDescriptionBytes+1)}, ErrInvalidItem},
		{"milestone without date", "project", NewItem{Type: "milestone", Title: "Release"}, ErrInvalidItem},
		{"event with reversed times", "project", NewItem{Type: "event", Title: "Meeting", Start: "2028-03-01T12:00:00Z", End: "2028-03-01T11:00:00Z"}, ErrInvalidItem},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := CreateItem(root, tc.parent, tc.input)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if err := ValidateProject(root); err != nil {
				t.Fatalf("invalid project after failure: %v", err)
			}
		})
	}
}

func TestPlanningFieldsOnEveryWorkItem(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project")
	if err := InitProject(root, "project", "Project"); err != nil {
		t.Fatal(err)
	}
	fields := PlanningFields{Status: "in-progress", Priority: "high", Severity: "major", PlannedStart: "2028-02-29", PlannedFinish: "2028-03-02"}
	project, version, err := ReadPlanning(root, "project")
	if err != nil || project.Type != "project" {
		t.Fatalf("read project: %v", err)
	}
	if err := UpdatePlanning(root, "project", version, fields); err != nil {
		t.Fatalf("update project: %v", err)
	}
	parents := map[string]string{"project": "project"}
	for _, step := range []struct {
		parent, kind    string
		start, end, due string
	}{
		{"project", "epic", "", "", ""},
		{"epic", "feature", "", "", ""},
		{"feature", "task", "", "", "2028-03-10"},
		{"project", "milestone", "", "", "2028-03-12"},
		{"project", "event", "2028-03-01T10:00:00Z", "2028-03-01T11:00:00Z", ""},
	} {
		id, err := CreateItem(root, parents[step.parent], NewItem{
			Type: step.kind, Title: step.kind, Status: fields.Status, Priority: fields.Priority, Severity: fields.Severity,
			PlannedStart: fields.PlannedStart, PlannedFinish: fields.PlannedFinish, Start: step.start, End: step.end, Due: step.due,
		})
		if err != nil {
			t.Fatalf("create %s: %v", step.kind, err)
		}
		parents[step.kind] = id
	}
	loaded, err := LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	for kind, id := range parents {
		item := findByID(&loaded, id)
		if item == nil || item.Status != fields.Status || item.Priority != fields.Priority || item.Severity != fields.Severity ||
			item.PlannedStart != fields.PlannedStart || item.PlannedFinish != fields.PlannedFinish {
			t.Errorf("%s planning fields: %+v", kind, item)
		}
	}
	event := findByID(&loaded, parents["event"])
	if event.Start != "2028-03-01T10:00:00Z" || event.End != "2028-03-01T11:00:00Z" {
		t.Fatalf("event timestamps changed: %+v", event)
	}
	task := findByID(&loaded, parents["task"])
	if task.Due != "2028-03-10" {
		t.Fatalf("task deadline changed: %+v", task)
	}
}

func TestPlanningUpdatePreservesAndRejectsConflicts(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "project.md")
	original := "---\r\ntype: project\r\nid: project\r\ntitle: Project # keep this comment\r\nstatus: custom\r\nassignees:\r\n  - alice\r\n---\r\n\r\n# Body\r\n"
	if err := os.WriteFile(path, []byte(original), 0o640); err != nil {
		t.Fatal(err)
	}
	item, version, err := ReadPlanning(root, "project")
	if err != nil {
		t.Fatal(err)
	}
	fields := PlanningFields{Status: item.Status, Priority: "urgent", PlannedStart: "2028-03-01", PlannedFinish: "2028-03-02"}
	if err := UpdatePlanning(root, "project", version, fields); err != nil {
		t.Fatal(err)
	}
	updated, newVersion, err := ReadPlanning(root, "project")
	if err != nil || updated.Description != "\r\n# Body\r\n" || updated.Status != "custom" ||
		len(updated.Assignees) != 1 || updated.Assignees[0] != "alice" || newVersion == version {
		t.Fatalf("updated item: %+v, %v", updated, err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "# keep this comment") {
		t.Fatalf("metadata comment lost: %v %q", err, data)
	}
	if err := UpdatePlanning(root, "project", version, fields); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision accepted: %v", err)
	}
	for _, bad := range []PlanningFields{
		{Status: "invented"}, {Priority: "immediate"}, {Severity: "invented"},
		{PlannedStart: "2028-02-30"}, {PlannedStart: "2028-03-02", PlannedFinish: "2028-03-01"},
	} {
		if err := UpdatePlanning(root, "project", newVersion, bad); !errors.Is(err, ErrInvalidItem) {
			t.Errorf("invalid fields accepted %+v: %v", bad, err)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(data) {
		t.Fatal("failed update modified the document")
	}
	external := strings.Replace(string(data), "Project", "External change", 1)
	if err := os.WriteFile(path, []byte(external), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := UpdatePlanning(root, "project", newVersion, fields); !errors.Is(err, ErrConflict) {
		t.Fatalf("external change was not detected: %v", err)
	}
	after, err = os.ReadFile(path)
	if err != nil || string(after) != external {
		t.Fatal("conflict overwrote external change")
	}
}
