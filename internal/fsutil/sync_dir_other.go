//go:build !unix

package fsutil

import "os"

// SyncDirectory is not implemented on non-Unix systems.
func SyncDirectory(_ *os.Root, _ string) error {
	return nil
}
