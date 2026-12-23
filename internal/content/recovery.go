package content

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// RecoveryInspection identifies possible interrupted writes, not their cause.
type RecoveryInspection struct {
	LockPresent bool
	Stages      []string
}

// InspectRecovery reads names without loading contents or following project links.
func InspectRecovery(path string) (RecoveryInspection, error) {
	path, err := normalizeProjectPath(path)
	if err != nil {
		return RecoveryInspection{}, err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return RecoveryInspection{}, fmt.Errorf("open project directory: %w", err)
	}
	var result RecoveryInspection
	walkErr := fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == ProjectLockName {
			result.LockPresent = true
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if isWriteStage(entry.Name()) {
			result.Stages = append(result.Stages, name)
			if entry.IsDir() {
				return fs.SkipDir
			}
		}
		return nil
	})
	closeErr := root.Close()
	if err := errors.Join(walkErr, closeErr); err != nil {
		return RecoveryInspection{}, fmt.Errorf("inspect project recovery: %w", err)
	}
	return result, nil
}
