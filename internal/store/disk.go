// Package store persists the coordinator's local state.
package store

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	stateFileName = "state"
	lockFileName  = "lock"
	stateMagic    = "VDCSTOR"
	stateVersion  = 1
	headerSize    = len(stateMagic) + 1 + sha256.Size
	maxStateSize  = 64 << 20
)

var (
	errDiskStoreUnsupported = errors.New("disk store is unsupported on this platform")
	errDiskStoreExists      = errors.New("disk store directory is already in use")
	errDiskStoreCorrupt     = errors.New("invalid disk store state")
	errDiskStoreTooLarge    = errors.New("disk store state exceeds the size limit")
	errDiskStoreUncertain   = errors.New("disk store durability is uncertain")
	errDiskStoreBusy        = errors.New("disk store is locked by another operation")
)

// diskStore uses a dedicated, private directory on a local filesystem. All users
// of the directory must leave its lock file in place, including between opens.
type diskStore struct {
	dir           string
	syncDirectory func(*os.File) error
}

// initializeDiskStore claims an empty directory before publishing any state. If
// interrupted after the claim, reopen the published state or explicitly choose
// a new empty directory. Initialization never reuses a claimed directory.
func initializeDiskStore(dir string, payload []byte) (*diskStore, error) {
	store, err := diskStoreAt(dir)
	if err != nil {
		return nil, err
	}
	if len(payload) > maxStateSize-headerSize {
		return nil, errDiskStoreTooLarge
	}
	err = store.withLock(true, func(directory *os.File) error {
		return store.commit(directory, payload)
	})
	if err != nil {
		return nil, err
	}
	return store, nil
}

func openDiskStore(dir string) (*diskStore, error) {
	store, err := diskStoreAt(dir)
	if err != nil {
		return nil, err
	}
	if _, err := store.read(); err != nil {
		return nil, err
	}
	return store, nil
}

func diskStoreAt(dir string) (*diskStore, error) {
	if !supportsDiskStore {
		return nil, errDiskStoreUnsupported
	}
	if dir == "" {
		return nil, errors.New("disk store requires a dedicated directory")
	}
	path, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	return &diskStore{dir: path, syncDirectory: (*os.File).Sync}, nil
}

func (s *diskStore) read() ([]byte, error) {
	var payload []byte
	err := s.withLock(false, func(directory *os.File) error {
		var err error
		payload, err = s.load()
		if err != nil {
			return err
		}
		return s.confirmDirectory(directory)
	})
	if err != nil {
		return nil, err
	}
	return payload, nil
}

// update runs change under the lock against the latest state. The callback
// must only compute the next state. A nil result confirms the current state
// without writing it again.
func (s *diskStore) update(change func([]byte) ([]byte, error)) error {
	return s.change(false, change)
}

// updateConfirmed confirms the existing file before a bounded remote exchange
// and keeps writers excluded until the resulting state is committed.
func (s *diskStore) updateConfirmed(exchange func([]byte) ([]byte, error)) error {
	return s.change(true, exchange)
}

func (s *diskStore) change(confirmFirst bool, change func([]byte) ([]byte, error)) error {
	return s.withLock(false, func(directory *os.File) error {
		current, err := s.load()
		if err != nil {
			return err
		}
		if confirmFirst {
			if err := s.confirmDirectory(directory); err != nil {
				return err
			}
		}
		next, err := change(current)
		if err != nil {
			return err
		}
		if next == nil {
			if confirmFirst {
				return nil
			}
			return s.confirmDirectory(directory)
		}
		return s.commit(directory, next)
	})
}

func (s *diskStore) withLock(initialize bool, run func(*os.File) error) error {
	directory, err := os.OpenFile(s.dir, os.O_RDONLY|safeOpenFlags, 0)
	if err != nil {
		return err
	}
	defer directory.Close()
	info, err := directory.Stat()
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return errors.New("disk store path must be a private directory")
	}

	flags := os.O_RDWR
	if initialize {
		_, err := directory.Readdirnames(1)
		if err == nil {
			return errDiskStoreExists
		}
		if !errors.Is(err, io.EOF) {
			return err
		}
		flags |= os.O_CREATE | os.O_EXCL
	} else if _, err := os.Lstat(filepath.Join(s.dir, stateFileName)); err != nil {
		// During initialization the new lock can be visible before the
		// initializer has acquired it. Wait for a later open once state exists.
		return err
	}
	lock, _, err := openPrivateRegularFile(filepath.Join(s.dir, lockFileName), flags)
	if err != nil {
		if initialize && errors.Is(err, os.ErrExist) {
			return errDiskStoreExists
		}
		return err
	}
	defer lock.Close()
	if err := lockDiskFile(lock); err != nil {
		return fmt.Errorf("lock disk store: %w", err)
	}
	return run(directory)
}

func openPrivateRegularFile(path string, flags int) (*os.File, os.FileInfo, error) {
	file, err := os.OpenFile(path, flags|safeOpenFlags, 0o600)
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		file.Close()
		return nil, nil, fmt.Errorf("disk store requires a private regular file at %q", path)
	}
	return file, info, nil
}

func (s *diskStore) load() ([]byte, error) {
	file, info, err := openPrivateRegularFile(filepath.Join(s.dir, stateFileName), os.O_RDONLY)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	if info.Size() < int64(headerSize) {
		return nil, fmt.Errorf("%w: incomplete header", errDiskStoreCorrupt)
	}
	if info.Size() > maxStateSize {
		return nil, errDiskStoreTooLarge
	}
	data := make([]byte, info.Size())
	if _, err := io.ReadFull(file, data); err != nil {
		return nil, fmt.Errorf("%w: read state: %w", errDiskStoreCorrupt, err)
	}
	if string(data[:len(stateMagic)]) != stateMagic || data[len(stateMagic)] != stateVersion {
		return nil, fmt.Errorf("%w: unknown format or version", errDiskStoreCorrupt)
	}
	payload := data[headerSize:]
	var storedDigest [sha256.Size]byte
	copy(storedDigest[:], data[len(stateMagic)+1:headerSize])
	if sha256.Sum256(payload) != storedDigest {
		return nil, fmt.Errorf("%w: checksum mismatch", errDiskStoreCorrupt)
	}
	return payload, nil
}

func (s *diskStore) commit(directory *os.File, payload []byte) error {
	if err := s.replace(payload); err != nil {
		return err
	}
	return s.confirmDirectory(directory)
}

// replace publishes a complete file. The caller still holds the lock and must
// sync the directory before treating the replacement as durable.
func (s *diskStore) replace(payload []byte) error {
	if len(payload) > maxStateSize-headerSize {
		return errDiskStoreTooLarge
	}

	file, err := os.CreateTemp(s.dir, ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()

	var header [headerSize]byte
	copy(header[:], stateMagic)
	header[len(stateMagic)] = stateVersion
	digest := sha256.Sum256(payload)
	copy(header[len(stateMagic)+1:], digest[:])
	if _, err := file.Write(header[:]); err != nil {
		return err
	}
	if _, err := file.Write(payload); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), filepath.Join(s.dir, stateFileName)); err != nil {
		return fmt.Errorf("%w: replace state: %w", errDiskStoreUncertain, err)
	}
	return nil
}

func (s *diskStore) confirmDirectory(directory *os.File) error {
	if err := s.syncDirectory(directory); err != nil {
		return fmt.Errorf("%w: sync directory: %w", errDiskStoreUncertain, err)
	}
	return nil
}
