package content

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/davidmolnarnet/firproject/internal/fsutil"
)

// ErrWriteRecoveryRequired means a write or its cleanup needs operator inspection.
var ErrWriteRecoveryRequired = errors.New("write requires manual recovery")

func newID(prefix string) (string, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", fmt.Errorf("generate id: %w", err)
	}
	return prefix + "-" + hex.EncodeToString(random[:]), nil
}

func ensureCollection(root *os.Root, name string) error {
	if err := root.Mkdir(name, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("create %s directory: %w", name, err)
	}
	info, err := root.Lstat(name)
	if err != nil {
		return fmt.Errorf("inspect %s directory: %w", name, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s must be a directory", name)
	}
	return nil
}

func stageAndPublish(root *os.Root, collection, id, operation string, write func(string) error) (err error) {
	return stageAndPublishWithSync(root, collection, id, operation, write, fsutil.SyncDirectory)
}

func stageAndPublishWithSync(root *os.Root, collection, id, operation string, write func(string) error, syncDir func(*os.Root, string) error) (err error) {
	if err := ensureCollection(root, collection); err != nil {
		return err
	}
	stage := ".fir-" + operation + "-" + id
	if err := root.Mkdir(stage, 0o700); err != nil {
		return fmt.Errorf("create staging directory: %w", err)
	}
	stageInfo, err := root.Lstat(stage)
	if err != nil {
		return fmt.Errorf("%w: inspect created staging directory: %w", ErrWriteRecoveryRequired, err)
	}
	if !stageInfo.IsDir() {
		return fmt.Errorf("%w: created staging directory was replaced", ErrWriteRecoveryRequired)
	}
	published := false
	defer func() {
		if err != nil && !published {
			if cleanupErr := removeOwnedStage(root, stage, stageInfo, true); cleanupErr != nil {
				err = errors.Join(err, fmt.Errorf("%w: remove staging directory: %w", ErrWriteRecoveryRequired, cleanupErr))
			} else if syncErr := syncDir(root, "."); syncErr != nil {
				err = errors.Join(err, fmt.Errorf("%w: staging directory was removed but cleanup sync failed: %w", ErrWriteRecoveryRequired, syncErr))
			}
		}
	}()
	if err := syncDir(root, "."); err != nil {
		return fmt.Errorf("sync staging parent directory: %w", err)
	}
	if err := write(stage); err != nil {
		return err
	}
	if err := checkStage(root, stage, stageInfo); err != nil {
		return err
	}
	if err := syncDir(root, stage); err != nil {
		return fmt.Errorf("sync staging directory: %w", err)
	}
	target := filepath.Join(collection, id)
	if _, err := root.Lstat(target); err == nil {
		return fmt.Errorf("destination already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check destination: %w", err)
	}
	if err := checkStage(root, stage, stageInfo); err != nil {
		return err
	}
	if err := root.Rename(stage, target); err != nil {
		return fmt.Errorf("publish item: %w", err)
	}
	published = true
	collectionErr := syncDir(root, collection)
	parentErr := syncDir(root, ".")
	if err := errors.Join(collectionErr, parentErr); err != nil {
		return fmt.Errorf("%w: item was published but directory sync failed: %w", ErrWriteRecoveryRequired, err)
	}
	return nil
}

func checkStage(root *os.Root, stage string, expected os.FileInfo) error {
	current, err := root.Lstat(stage)
	if err != nil {
		return fmt.Errorf("inspect staging entry %q; inspect it before recovery: %w", stage, err)
	}
	if !os.SameFile(current, expected) {
		return fmt.Errorf("staging entry %q was replaced; inspect it before recovery", stage)
	}
	return nil
}

func removeOwnedStage(root *os.Root, stage string, expected os.FileInfo, recursive bool) error {
	if err := checkStage(root, stage, expected); err != nil {
		return err
	}
	if recursive {
		return root.RemoveAll(stage)
	}
	return root.Remove(stage)
}

func writeNewFile(root *os.Root, path string, data []byte) error {
	file, err := root.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	return finishWrite(file, writeErr)
}

func finishWrite(file interface {
	Sync() error
	Close() error
}, writeErr error) error {
	var syncErr error
	if writeErr == nil {
		if err := file.Sync(); err != nil {
			syncErr = fmt.Errorf("sync file: %w", err)
		}
	}
	return errors.Join(writeErr, syncErr, file.Close())
}
