//go:build unix

package fsutil

import (
	"errors"
	"fmt"
	"os"
)

// SyncDirectory flushes a directory's entries to its filesystem.
func SyncDirectory(root *os.Root, name string) error {
	directory, err := root.Open(name)
	if err != nil {
		return err
	}
	info, err := directory.Stat()
	if err == nil && !info.IsDir() {
		err = fmt.Errorf("not a directory")
	}
	if err == nil {
		err = directory.Sync()
	}
	return errors.Join(err, directory.Close())
}
