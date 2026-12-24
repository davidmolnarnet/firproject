package content

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type testSyncCloser struct {
	calls             []string
	syncErr, closeErr error
}

func (f *testSyncCloser) Sync() error {
	f.calls = append(f.calls, "sync")
	return f.syncErr
}

func (f *testSyncCloser) Close() error {
	f.calls = append(f.calls, "close")
	return f.closeErr
}

func TestInterruptedWritesPreserveStagedData(t *testing.T) {
	for _, tc := range []struct {
		name, stage string
		directory   bool
		timer       bool
	}{
		{"item creation", ".fir-create-item", true, false},
		{"comment creation", ".fir-comment-comment", true, false},
		{"attachment upload", ".fir-upload-attachment", true, false},
		{"time creation", ".fir-time-entry", true, false},
		{"document edit", ".fir-edit-document", false, false},
		{"timer edit", ".fir-edit-timer", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeObject(t, root, "project.md", "project", "project")
			parent := root
			if tc.timer {
				id, err := StartTimer(root, "project", "user", "", time.Now())
				if err != nil {
					t.Fatal(err)
				}
				parent = filepath.Join(root, "time", id)
			}
			stage := filepath.Join(parent, tc.stage)
			dataPath := stage
			if tc.directory {
				if err := os.Mkdir(stage, 0o700); err != nil {
					t.Fatal(err)
				}
				dataPath = filepath.Join(stage, "data")
			}
			if err := os.WriteFile(dataPath, []byte("unpublished data"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := ValidateProject(root); !errors.Is(err, ErrWriteRecoveryRequired) || !strings.Contains(err.Error(), "possible interrupted write") || !strings.Contains(err.Error(), stage) {
				t.Fatalf("interrupted write was not identified: %v", err)
			}
			if _, err := AddComment(root, "project", "user", "new comment"); err == nil {
				t.Fatal("mutation accepted while an interrupted write required inspection")
			}
			data, err := os.ReadFile(dataPath)
			if err != nil || string(data) != "unpublished data" {
				t.Fatalf("staged data changed: %q, %v", data, err)
			}
			if err := os.Rename(stage, filepath.Join(t.TempDir(), "preserved")); err != nil {
				t.Fatal(err)
			}
			if err := ValidateProject(root); err != nil {
				t.Fatalf("project invalid after preserving staged data: %v", err)
			}
		})
	}
}

func TestFinishWrite(t *testing.T) {
	writeErr := errors.New("write failure")
	syncErr := errors.New("sync failure")
	closeErr := errors.New("close failure")
	for _, tc := range []struct {
		name                        string
		writeErr, syncErr, closeErr error
		calls                       []string
		want                        []error
	}{
		{"success", nil, nil, nil, []string{"sync", "close"}, nil},
		{"write and close failure", writeErr, nil, closeErr, []string{"close"}, []error{writeErr, closeErr}},
		{"sync and close failure", nil, syncErr, closeErr, []string{"sync", "close"}, []error{syncErr, closeErr}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := &testSyncCloser{syncErr: tc.syncErr, closeErr: tc.closeErr}
			err := finishWrite(file, tc.writeErr)
			if len(tc.want) == 0 && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			for _, want := range tc.want {
				if !errors.Is(err, want) {
					t.Errorf("error %v does not include %v", err, want)
				}
			}
			if !reflect.DeepEqual(file.calls, tc.calls) {
				t.Errorf("calls = %v, want %v", file.calls, tc.calls)
			}
		})
	}
}

func TestStageAndPublishRejectsSyncFailure(t *testing.T) {
	path := t.TempDir()
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	syncErr := errors.New("sync failure")
	file := &testSyncCloser{syncErr: syncErr}
	err = stageAndPublish(root, "items", "item", "test", func(stage string) error {
		if err := os.WriteFile(filepath.Join(path, stage, "data"), []byte("content"), 0o600); err != nil {
			return err
		}
		return finishWrite(file, nil)
	})
	if !errors.Is(err, syncErr) {
		t.Fatalf("got %v, want sync failure", err)
	}
	for _, name := range []string{".fir-test-item", filepath.Join("items", "item")} {
		if _, err := os.Lstat(filepath.Join(path, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s remains after sync failure: %v", name, err)
		}
	}
}

func TestStageDirectorySyncFailures(t *testing.T) {
	for _, tc := range []struct {
		name      string
		failCall  int
		wantCalls []string
		published bool
	}{
		{"staging parent", 1, []string{".", "."}, false},
		{"staging directory", 2, []string{".", ".fir-test-item", "."}, false},
		{"published collection", 3, []string{".", ".fir-test-item", "items", "."}, true},
		{"published parent", 4, []string{".", ".fir-test-item", "items", "."}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := t.TempDir()
			root, err := os.OpenRoot(path)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			syncErr := errors.New("directory sync failed")
			var calls []string
			syncDir := func(_ *os.Root, name string) error {
				calls = append(calls, name)
				if len(calls) == tc.failCall {
					return syncErr
				}
				return nil
			}
			err = stageAndPublishWithSync(root, "items", "item", "test", func(stage string) error {
				return os.WriteFile(filepath.Join(path, stage, "data"), []byte("content"), 0o600)
			}, syncDir)
			if !errors.Is(err, syncErr) || errors.Is(err, ErrWriteRecoveryRequired) != tc.published {
				t.Fatalf("unexpected sync error: %v", err)
			}
			if !reflect.DeepEqual(calls, tc.wantCalls) {
				t.Fatalf("sync calls = %v, want %v", calls, tc.wantCalls)
			}
			target := filepath.Join(path, "items", "item", "data")
			data, readErr := os.ReadFile(target)
			if tc.published {
				if readErr != nil || string(data) != "content" {
					t.Fatalf("published content changed: %q, %v", data, readErr)
				}
			} else if !errors.Is(readErr, os.ErrNotExist) {
				t.Fatalf("content was published before sync: %q, %v", data, readErr)
			}
			if _, err := os.Lstat(filepath.Join(path, ".fir-test-item")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected staging directory: %v", err)
			}
		})
	}
}

func TestStageCleanupSyncFailureRequiresRecovery(t *testing.T) {
	path := t.TempDir()
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	writeErr := errors.New("staged write failed")
	syncErr := errors.New("cleanup sync failed")
	calls := 0
	err = stageAndPublishWithSync(root, "items", "item", "test", func(stage string) error {
		if err := os.WriteFile(filepath.Join(path, stage, "data"), []byte("content"), 0o600); err != nil {
			return err
		}
		return writeErr
	}, func(_ *os.Root, name string) error {
		if name != "." {
			t.Errorf("unexpected directory sync: %q", name)
		}
		calls++
		if calls == 2 {
			return syncErr
		}
		return nil
	})
	if !errors.Is(err, writeErr) || !errors.Is(err, syncErr) || !errors.Is(err, ErrWriteRecoveryRequired) {
		t.Fatalf("cleanup sync failure did not preserve both errors and require recovery: %v", err)
	}
	if calls != 2 {
		t.Fatalf("directory sync called %d times, want 2", calls)
	}
	for _, name := range []string{".fir-test-item", filepath.Join("items", "item")} {
		if _, err := os.Lstat(filepath.Join(path, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s unexpectedly exists: %v", name, err)
		}
	}
}

func TestDocumentCleanupSyncFailureRequiresRecovery(t *testing.T) {
	path := t.TempDir()
	if err := os.WriteFile(filepath.Join(path, "item.md"), []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	syncErr := errors.New("cleanup sync failed")
	calls := 0
	err = replaceDocumentWithSync(root, "item.md", revision([]byte("stale")), []byte("updated"), func(_ *os.Root, name string) error {
		if name != "." {
			t.Errorf("unexpected directory sync: %q", name)
		}
		calls++
		if calls == 2 {
			return syncErr
		}
		return nil
	})
	if !errors.Is(err, ErrConflict) || !errors.Is(err, syncErr) || !errors.Is(err, ErrWriteRecoveryRequired) {
		t.Fatalf("cleanup sync failure did not preserve conflict and require recovery: %v", err)
	}
	data, readErr := os.ReadFile(filepath.Join(path, "item.md"))
	if readErr != nil || string(data) != "original" {
		t.Fatalf("original document changed: %q, %v", data, readErr)
	}
	entries, readErr := os.ReadDir(path)
	if readErr != nil || len(entries) != 1 || entries[0].Name() != "item.md" || calls != 2 {
		t.Fatalf("unexpected entries or sync calls: %v, %v, %d", entries, readErr, calls)
	}
}

func TestReplaceDocumentDirectorySyncFailures(t *testing.T) {
	for _, failCall := range []int{1, 2} {
		t.Run(map[int]string{1: "before publication", 2: "after publication"}[failCall], func(t *testing.T) {
			path := t.TempDir()
			original := []byte("original")
			if err := os.WriteFile(filepath.Join(path, "item.md"), original, 0o600); err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(path)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			syncErr := errors.New("directory sync failed")
			calls := 0
			err = replaceDocumentWithSync(root, "item.md", revision(original), []byte("updated"), func(_ *os.Root, name string) error {
				if name != "." {
					t.Errorf("unexpected directory sync: %q", name)
				}
				calls++
				if calls == failCall {
					return syncErr
				}
				return nil
			})
			if !errors.Is(err, syncErr) || errors.Is(err, ErrWriteRecoveryRequired) != (failCall == 2) {
				t.Fatalf("unexpected sync error: %v", err)
			}
			want := "original"
			if failCall == 2 {
				want = "updated"
			}
			got, err := os.ReadFile(filepath.Join(path, "item.md"))
			if err != nil || string(got) != want {
				t.Fatalf("document = %q, %v; want %q", got, err, want)
			}
			entries, err := os.ReadDir(path)
			if err != nil || len(entries) != 1 || entries[0].Name() != "item.md" {
				t.Fatalf("unexpected staging entries: %v, %v", entries, err)
			}
		})
	}
}

func TestStageAndPublishPreservesReplacedStage(t *testing.T) {
	for _, writeFails := range []bool{false, true} {
		t.Run(map[bool]string{false: "before publication", true: "during cleanup"}[writeFails], func(t *testing.T) {
			path := t.TempDir()
			root, err := os.OpenRoot(path)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			writeErr := errors.New("write failed")
			err = stageAndPublish(root, "items", "item", "test", func(stage string) error {
				original := filepath.Join(path, stage)
				if err := os.WriteFile(filepath.Join(original, "data"), []byte("original"), 0o600); err != nil {
					return err
				}
				if err := os.Rename(original, filepath.Join(path, "preserved")); err != nil {
					return err
				}
				if err := os.Mkdir(original, 0o700); err != nil {
					return err
				}
				if err := os.WriteFile(filepath.Join(original, "data"), []byte("replacement"), 0o600); err != nil {
					return err
				}
				if writeFails {
					return writeErr
				}
				return nil
			})
			if err == nil || !strings.Contains(err.Error(), "was replaced") {
				t.Fatalf("replaced stage was not reported: %v", err)
			}
			if !errors.Is(err, ErrWriteRecoveryRequired) {
				t.Fatalf("manual recovery was not reported: %v", err)
			}
			if writeFails && !errors.Is(err, writeErr) {
				t.Fatalf("original write error was lost: %v", err)
			}
			for name, want := range map[string]string{
				"preserved/data":      "original",
				".fir-test-item/data": "replacement",
			} {
				got, err := os.ReadFile(filepath.Join(path, filepath.FromSlash(name)))
				if err != nil || string(got) != want {
					t.Errorf("%s = %q, %v; want %q", name, got, err, want)
				}
			}
			if _, err := os.Lstat(filepath.Join(path, "items", "item")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("replacement was published: %v", err)
			}
		})
	}
}

func TestRemoveOwnedStagePreservesReplacedFile(t *testing.T) {
	path := t.TempDir()
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := os.WriteFile(filepath.Join(path, ".fir-edit-test"), []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	original, err := root.Lstat(".fir-edit-test")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(path, ".fir-edit-test"), filepath.Join(path, "preserved")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, ".fir-edit-test"), []byte("replacement"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkStage(root, ".fir-edit-test", original); err == nil || !strings.Contains(err.Error(), "was replaced") {
		t.Fatalf("replacement was not rejected before publication: %v", err)
	}
	if err := removeOwnedStage(root, ".fir-edit-test", original, false); err == nil || !strings.Contains(err.Error(), "was replaced") {
		t.Fatalf("replacement was not rejected during cleanup: %v", err)
	}
	for name, want := range map[string]string{".fir-edit-test": "replacement", "preserved": "original"} {
		got, err := os.ReadFile(filepath.Join(path, name))
		if err != nil || string(got) != want {
			t.Errorf("%s = %q, %v; want %q", name, got, err, want)
		}
	}
}
