package backup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/davidmolnarnet/firproject/internal/content"
)

type testSnapshotSource struct {
	io.Reader
	closeErr error
	closed   bool
}

func (s *testSnapshotSource) Close() error {
	s.closed = true
	return s.closeErr
}

type testSnapshotTarget struct {
	writeErr, syncErr, closeErr error
	synced, closed              bool
	cancelOnClose               context.CancelFunc
}

func (t *testSnapshotTarget) Write(p []byte) (int, error) {
	if t.writeErr != nil {
		return 0, t.writeErr
	}
	return len(p), nil
}

func (t *testSnapshotTarget) Sync() error {
	t.synced = true
	return t.syncErr
}

func (t *testSnapshotTarget) Close() error {
	t.closed = true
	if t.cancelOnClose != nil {
		t.cancelOnClose()
	}
	return t.closeErr
}

type repeatingBytes struct{}

func (repeatingBytes) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

type failingSnapshotReader struct{ err error }

func (r failingSnapshotReader) Read([]byte) (int, error) {
	return 0, r.err
}

type cancellingSnapshotReader struct {
	reader io.Reader
	cancel context.CancelFunc
}

func (r cancellingSnapshotReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.cancel()
	return n, err
}

func TestCopySnapshotFileSyncAndFailures(t *testing.T) {
	writeErr := errors.New("write failure")
	readErr := errors.New("read failure")
	sourceErr := errors.New("source close failure")
	syncErr := errors.New("sync failure")
	closeErr := errors.New("target close failure")
	for _, tc := range []struct {
		name                                   string
		reader                                 io.Reader
		writeErr, sourceErr, syncErr, closeErr error
		wantSync                               bool
		want                                   []error
		oversized                              bool
	}{
		{name: "success", reader: strings.NewReader("content"), wantSync: true},
		{name: "empty file", reader: strings.NewReader(""), wantSync: true},
		{name: "maximum size", reader: io.LimitReader(repeatingBytes{}, content.MaxAttachmentSize), wantSync: true},
		{name: "sync and close failure", reader: strings.NewReader("content"), syncErr: syncErr, closeErr: closeErr, wantSync: true, want: []error{syncErr, closeErr}},
		{name: "write and close failure", reader: strings.NewReader("content"), writeErr: writeErr, closeErr: closeErr, want: []error{writeErr, closeErr}},
		{name: "read failure", reader: failingSnapshotReader{err: readErr}, want: []error{readErr}},
		{name: "source close failure", reader: strings.NewReader("content"), sourceErr: sourceErr, want: []error{sourceErr}},
		{name: "oversized file", reader: io.LimitReader(repeatingBytes{}, content.MaxAttachmentSize+1), oversized: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := &testSnapshotSource{Reader: tc.reader, closeErr: tc.sourceErr}
			target := &testSnapshotTarget{writeErr: tc.writeErr, syncErr: tc.syncErr, closeErr: tc.closeErr}
			err := copySnapshotFile(context.Background(), source, target)
			if len(tc.want) == 0 && !tc.oversized && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			for _, want := range tc.want {
				if !errors.Is(err, want) {
					t.Errorf("error %v does not include %v", err, want)
				}
			}
			if tc.oversized && (err == nil || !strings.Contains(err.Error(), "exceeds content size limit")) {
				t.Fatalf("oversized file was not rejected: %v", err)
			}
			if !source.closed || !target.closed || target.synced != tc.wantSync {
				t.Fatalf("source closed %t, target closed %t, target synced %t", source.closed, target.closed, target.synced)
			}
		})
	}
}

func TestCopySnapshotFileCancellation(t *testing.T) {
	for _, before := range []bool{true, false} {
		t.Run(map[bool]string{true: "before copy", false: "during copy"}[before], func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var reader io.Reader = strings.NewReader("content")
			if before {
				cancel()
			} else {
				reader = cancellingSnapshotReader{reader: reader, cancel: cancel}
			}
			source := &testSnapshotSource{Reader: reader}
			target := &testSnapshotTarget{}
			if err := copySnapshotFile(ctx, source, target); !errors.Is(err, context.Canceled) {
				t.Fatalf("cancelled copy was not reported: %v", err)
			}
			if target.synced || !source.closed || !target.closed {
				t.Fatalf("cancelled copy: source closed %t, target closed %t, target synced %t", source.closed, target.closed, target.synced)
			}
		})
	}
}

func TestCopySnapshotFileCancellationDuringClose(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	source := &testSnapshotSource{Reader: strings.NewReader("content")}
	target := &testSnapshotTarget{cancelOnClose: cancel}
	if err := copySnapshotFile(ctx, source, target); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation during close was not reported: %v", err)
	}
}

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
