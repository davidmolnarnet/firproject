package preview

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/davidmolnarnet/firproject/internal/backup"
)

type backupState struct {
	mu       sync.Mutex
	pending  bool
	running  bool
	lastSave time.Time
	lastErr  error
}

type backupView struct {
	Pending  bool
	LastSave string
	Failed   bool
}

// EnableBackup starts a bounded, coalescing worker. Call stop before shutdown.
// The repository must already have been explicitly initialized by backup.Init.
func (s *Server) EnableBackup(parent context.Context, directory string) (stop func(), err error) {
	if s.backup != nil {
		return nil, fmt.Errorf("Git backup is already configured")
	}
	store, err := backup.Open(parent, directory, s.root)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	state := &backupState{pending: true}
	s.backup = state
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		var retryAfter time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				state.mu.Lock()
				if !state.pending || time.Now().Before(retryAfter) {
					state.mu.Unlock()
					continue
				}
				state.pending = false
				state.running = true
				state.mu.Unlock()
				err := store.Snapshot(ctx, s.contentMu.RLocker())
				state.mu.Lock()
				state.running = false
				state.lastErr = err
				if err == nil {
					state.lastSave = time.Now().UTC()
				} else {
					state.pending = true
				}
				state.mu.Unlock()
				if err != nil && ctx.Err() == nil {
					s.log.Printf("automatic Git backup: %v", err)
				}
				if err != nil {
					retryAfter = time.Now().Add(30 * time.Second)
				} else {
					retryAfter = time.Time{}
				}
			}
		}
	}()
	var stopOnce sync.Once
	return func() {
		stopOnce.Do(func() {
			cancel()
			<-done
			flush, stopFlush := context.WithTimeout(context.Background(), 10*time.Second)
			defer stopFlush()
			if err := store.Snapshot(flush, s.contentMu.RLocker()); err != nil {
				s.log.Printf("final Git backup: %v; project files remain saved locally", err)
			}
		})
	}, nil
}

func (s *Server) requestBackup() {
	if s.backup == nil {
		return
	}
	s.backup.mu.Lock()
	s.backup.pending = true
	s.backup.mu.Unlock()
}

func (s *Server) backupView() *backupView {
	if s.backup == nil {
		return nil
	}
	s.backup.mu.Lock()
	defer s.backup.mu.Unlock()
	view := &backupView{Pending: s.backup.pending || s.backup.running, Failed: s.backup.lastErr != nil}
	if !s.backup.lastSave.IsZero() {
		view.LastSave = s.backup.lastSave.Format(time.RFC3339)
	}
	return view
}

type backupResponse struct {
	http.ResponseWriter
	status int
}

func (w *backupResponse) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func backupMutation(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	switch r.URL.Path {
	case "/new", "/edit-text", "/edit-planning", "/move-status", "/comment", "/upload", "/time":
		return true
	default:
		return false
	}
}
