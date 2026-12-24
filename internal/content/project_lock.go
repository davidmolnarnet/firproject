package content

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/davidmolnarnet/firproject/internal/fsutil"
)

// ProjectLockName is reserved for the running preview's empty lock directory.
const ProjectLockName = ".fir-server-lock"

// ProjectLock holds exclusive preview ownership of a project's directory.
type ProjectLock struct {
	root *os.Root
	info os.FileInfo
	sync func(*os.Root, string) error
}

func normalizeProjectPath(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("project path must not be empty")
	}
	original, err := os.Lstat(projectPathWithoutTrailingDots(path))
	if err != nil {
		return "", fmt.Errorf("inspect original project path: %w", err)
	}
	if !original.IsDir() {
		return "", fmt.Errorf("project must be a directory, not a symlink or file")
	}
	cleaned := filepath.Clean(path)
	info, err := os.Lstat(cleaned)
	if err != nil {
		return "", fmt.Errorf("inspect project directory: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("project must be a directory, not a symlink or file")
	}
	resolved, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("inspect original project path: %w", err)
	}
	if !os.SameFile(info, original) || !os.SameFile(original, resolved) {
		return "", fmt.Errorf("project path resolves differently after cleaning; use an unambiguous path")
	}
	return cleaned, nil
}

func projectPathWithoutTrailingDots(path string) string {
	for {
		directory, name := filepath.Split(path)
		if name != "" && name != "." {
			return path
		}
		if directory == "" {
			return "."
		}
		trimmed := strings.TrimRightFunc(directory, func(r rune) bool {
			return r <= 127 && os.IsPathSeparator(uint8(r))
		})
		volume := filepath.VolumeName(directory)
		if len(trimmed) == len(volume) {
			if len(directory) == len(volume) {
				return directory
			}
			return directory[:len(volume)+1]
		}
		path = trimmed
	}
}

// AcquireProjectLock fails closed if another server or an orphaned lock exists.
func AcquireProjectLock(path string) (*ProjectLock, error) {
	return acquireProjectLockWithSync(path, fsutil.SyncDirectory)
}

func acquireProjectLockWithSync(path string, syncDir func(*os.Root, string) error) (*ProjectLock, error) {
	path, err := normalizeProjectPath(path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, fmt.Errorf("open project directory: %w", err)
	}
	if err := root.Mkdir(ProjectLockName, 0o700); err != nil {
		closeErr := root.Close()
		if errors.Is(err, os.ErrExist) {
			return nil, errors.Join(fmt.Errorf("project is already in use or its server lock needs inspection: %w", err), closeErr)
		}
		return nil, errors.Join(fmt.Errorf("create project server lock: %w", err), closeErr)
	}
	lockInfo, err := root.Lstat(ProjectLockName)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("inspect created project server lock; lock needs inspection: %w", err), root.Close())
	}
	if !lockInfo.IsDir() {
		return nil, errors.Join(fmt.Errorf("created project server lock was replaced; lock needs inspection"), root.Close())
	}
	if err := syncDir(root, "."); err != nil {
		return nil, errors.Join(fmt.Errorf("%w: sync project server lock; lock needs inspection: %w", ErrWriteRecoveryRequired, err), root.Close())
	}
	current, err := root.Lstat(ProjectLockName)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("%w: inspect project server lock after sync: %w", ErrWriteRecoveryRequired, err), root.Close())
	}
	if !current.IsDir() || !os.SameFile(current, lockInfo) {
		return nil, errors.Join(fmt.Errorf("%w: project server lock was replaced; inspect it before recovery", ErrWriteRecoveryRequired), root.Close())
	}
	return &ProjectLock{root: root, info: lockInfo, sync: syncDir}, nil
}

// Close releases the lock without removing any unexpected contents.
func (l *ProjectLock) Close() error {
	return l.release(true)
}

// Preserve leaves the lock in place so an operator must inspect the project.
func (l *ProjectLock) Preserve() error {
	return l.release(false)
}

func (l *ProjectLock) release(remove bool) error {
	if l.root == nil {
		return nil
	}
	info, err := l.root.Lstat(ProjectLockName)
	if err == nil {
		if !info.IsDir() || !os.SameFile(info, l.info) {
			err = fmt.Errorf("server lock was replaced or is not a directory; inspect it before removal")
		} else if remove {
			err = l.root.Remove(ProjectLockName)
			if err == nil {
				if syncErr := l.sync(l.root, "."); syncErr != nil {
					err = fmt.Errorf("lock was removed but directory sync failed: %w", syncErr)
				}
			}
		}
	}
	closeErr := l.root.Close()
	l.root = nil
	if err != nil {
		err = fmt.Errorf("release project server lock: %w", err)
	}
	return errors.Join(err, closeErr)
}
