package content

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestPersistentTimerOwnershipAndSingleActiveTimer(t *testing.T) {
	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	task := filepath.Join(root, "tasks", "task")
	writeObject(t, task, "task.md", "task", "task")
	now := time.Date(2026, 12, 22, 10, 0, 0, 900000000, time.UTC)
	id, err := StartTimer(root, "task", "test-user", "Working notes", now)
	if err != nil {
		t.Fatal(err)
	}
	project, err := LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	owner, entry, found := ActiveTimer(project, "test-user")
	if !found || owner.ID != "task" || entry.ID != id || entry.Notes != "Working notes" {
		t.Fatal("timer did not persist on its owner")
	}
	if _, err := StartTimer(root, "project", "test-user", "", now); !errors.Is(err, ErrTimerRunning) {
		t.Fatal("same author could start a second timer on another item")
	}
	if _, err := StartTimer(root, "project", "other-user", "", now); err != nil {
		t.Fatal("different users could not track time independently")
	}
	if err := StopTimer(root, "task", id, "other-user", entry.Revision, now.Add(time.Second)); !errors.Is(err, ErrTimeForbidden) {
		t.Fatal("another author could stop the timer")
	}
	if err := StopTimer(root, "task", id, "test-user", "stale", now.Add(time.Second)); !errors.Is(err, ErrConflict) {
		t.Fatal("stale timer stop accepted")
	}
	if err := StopTimer(root, "task", id, "test-user", entry.Revision, now.Add(250*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if err := StopTimer(root, "task", id, "test-user", entry.Revision, now.Add(time.Second)); !errors.Is(err, ErrConflict) {
		t.Fatal("a stopped timer could be stopped a second time")
	}
	project, err = LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, found := ActiveTimer(project, "test-user"); found {
		t.Fatal("stopped timer remained active")
	}
	if _, err := StartTimer(root, "project", "test-user", "", now.Add(time.Minute)); err != nil {
		t.Fatal("author could not start a later timer")
	}
}

func TestManualTimeValidationAndPreservation(t *testing.T) {
	root := t.TempDir()
	writeObject(t, root, "project.md", "project", "project")
	before, err := os.ReadFile(filepath.Join(root, "project.md"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	for _, invalid := range []struct {
		author, notes string
		start, finish time.Time
	}{
		{"invalid author", "", now.Add(-time.Hour), now},
		{"user", strings.Repeat("x", 1001), now.Add(-time.Hour), now},
		{"user", "", now, now},
		{"user", "", now, now.Add(-time.Hour)},
		{"user", "", now, now.Add(time.Hour)},
	} {
		if _, err := AddTime(root, "project", invalid.author, invalid.notes, invalid.start, invalid.finish, now); !errors.Is(err, ErrInvalidItem) {
			t.Fatalf("invalid time record accepted: %v", err)
		}
	}
	for range 2 {
		if _, err := AddTime(root, "project", "user", "Manual <notes>", now.Add(-time.Hour), now, now); err != nil {
			t.Fatal("valid overlapping manual records were not supported")
		}
	}
	project, err := LoadProject(root)
	if err != nil || len(project.TimeEntries) != 2 || project.TimeEntries[0].Source != "manual" {
		t.Fatalf("manual time did not round-trip: %v", err)
	}
	after, err := os.ReadFile(filepath.Join(root, "project.md"))
	if err != nil || string(before) != string(after) {
		t.Fatal("tracking time modified the owner's Markdown")
	}
	comment, err := AddComment(root, "project", "user", "Comment")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := StartTimer(root, comment, "user", "", now); !errors.Is(err, ErrItemNotFound) {
		t.Fatal("timer was attached to a comment")
	}
}

func TestTimeNotesRoundTrip(t *testing.T) {
	for _, tc := range []struct{ name, notes string }{
		{"empty", ""},
		{"leading newline", "\nDraft <notes>"},
		{"mixed line endings", "\r\nFirst\nSecond\rThird\r\n"},
		{"whitespace", "\n\n  \n"},
		{"escaped characters", "quotes: \" \\ \x00 \u00e1"},
	} {
		for _, kind := range []string{"manual", "timer"} {
			t.Run(tc.name+"/"+kind, func(t *testing.T) {
				root := t.TempDir()
				writeObject(t, root, "project.md", "project", "project")
				now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
				var id string
				var err error
				if kind == "manual" {
					id, err = AddTime(root, "project", "user", tc.notes, now.Add(-time.Hour), now, now)
				} else {
					id, err = StartTimer(root, "project", "user", tc.notes, now)
				}
				if err != nil {
					t.Fatal(err)
				}
				project, err := LoadProject(root)
				if err != nil || len(project.TimeEntries) != 1 || project.TimeEntries[0].Notes != tc.notes {
					t.Fatalf("time notes did not round-trip: %+v, %v", project.TimeEntries, err)
				}
				if kind == "timer" {
					err = StopTimer(root, "project", id, "user", project.TimeEntries[0].Revision, now.Add(time.Second))
					if err != nil {
						t.Fatal(err)
					}
					project, err = LoadProject(root)
					if err != nil || len(project.TimeEntries) != 1 || project.TimeEntries[0].Notes != tc.notes {
						t.Fatalf("stopping timer altered notes: %+v, %v", project.TimeEntries, err)
					}
				}
			})
		}
	}
}

func TestTimeFilesRejectInvalidContentAndLinks(t *testing.T) {
	for _, mode := range []string{"unknown field", "duplicate active", "symlink"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			writeObject(t, root, "project.md", "project", "project")
			id, err := StartTimer(root, "project", "user", "", time.Now())
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "time", id, "entry.yaml")
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "unknown field":
				if err := os.WriteFile(path, append(data, []byte("unsupported: true\n")...), 0o600); err != nil {
					t.Fatal(err)
				}
			case "duplicate active":
				var entry TimeEntry
				if err := yaml.Unmarshal(data, &entry); err != nil {
					t.Fatal(err)
				}
				entry.ID = "duplicate-active"
				other := filepath.Join(root, "time", entry.ID)
				if err := os.Mkdir(other, 0o700); err != nil {
					t.Fatal(err)
				}
				data, err := yaml.Marshal(entry)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(other, "entry.yaml"), data, 0o600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if runtime.GOOS == "windows" {
					t.Skip("symlink creation may require additional privileges")
				}
				outside := filepath.Join(t.TempDir(), "entry.yaml")
				if err := os.Rename(path, outside); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, path); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := LoadProject(root); err == nil {
				t.Fatal("invalid time content was accepted")
			}
		})
	}
}
