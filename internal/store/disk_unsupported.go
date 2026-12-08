//go:build !darwin && !linux

package store

import "os"

const (
	supportsDiskStore = false
	safeOpenFlags     = 0
)

func lockDiskFile(*os.File) error {
	return errDiskStoreUnsupported
}
