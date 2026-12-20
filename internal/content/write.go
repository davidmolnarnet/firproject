package content

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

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
	if err := ensureCollection(root, collection); err != nil {
		return err
	}
	stage := ".fir-" + operation + "-" + id
	if err := root.Mkdir(stage, 0o700); err != nil {
		return fmt.Errorf("create staging directory: %w", err)
	}
	defer func() {
		if err != nil {
			if cleanupErr := root.RemoveAll(stage); cleanupErr != nil {
				err = fmt.Errorf("operation failed (%v); remove staging directory: %w", err, cleanupErr)
			}
		}
	}()
	if err := write(stage); err != nil {
		return err
	}
	target := filepath.Join(collection, id)
	if _, err := root.Lstat(target); err == nil {
		return fmt.Errorf("destination already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check destination: %w", err)
	}
	if err := root.Rename(stage, target); err != nil {
		return fmt.Errorf("publish item: %w", err)
	}
	return nil
}

func writeNewFile(root *os.Root, path string, data []byte) error {
	file, err := root.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		return errors.Join(writeErr, closeErr)
	}
	return nil
}
