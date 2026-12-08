//go:build darwin || linux

package store

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestDiskStoreReopensCommittedState(t *testing.T) {
	dir := t.TempDir()
	store := initializedStore(t, dir)
	lockPath := filepath.Join(dir, lockFileName)
	before, err := os.Stat(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.update(func(current []byte) ([]byte, error) {
		return append(current, "-updated"...), nil
	}); err != nil {
		t.Fatal(err)
	}
	reopened, err := openDiskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	assertState(t, reopened, "original-updated")
	statePath := filepath.Join(dir, stateFileName)
	published, err := os.Stat(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.update(func([]byte) ([]byte, error) { return nil, nil }); err != nil {
		t.Fatal(err)
	}
	current, err := os.Stat(statePath)
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) || !os.SameFile(published, current) {
		t.Fatal("reopen or no-op replaced a stable file")
	}
	if _, err := initializeDiskStore(dir, []byte("different")); !errors.Is(err, errDiskStoreExists) {
		t.Fatalf("reinitialize = %v, want initialized error", err)
	}
	assertState(t, reopened, "original-updated")
}

func TestDiskStoreRejectsMissingStateAndLock(t *testing.T) {
	dir := t.TempDir()
	initializedStore(t, dir)
	statePath := filepath.Join(dir, stateFileName)
	lockPath := filepath.Join(dir, lockFileName)
	if err := os.Remove(lockPath); err != nil {
		t.Fatal(err)
	}
	if _, err := openDiskStore(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("open without lock = %v, want missing file error", err)
	}
	if _, err := initializeDiskStore(dir, nil); !errors.Is(err, errDiskStoreExists) {
		t.Fatalf("initialize without lock = %v, want initialized error", err)
	}
	if _, err := os.Lstat(lockPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stat missing lock after initialize = %v", err)
	}

	dir = t.TempDir()
	initializedStore(t, dir)
	statePath = filepath.Join(dir, stateFileName)
	if err := os.Rename(statePath, filepath.Join(dir, ".state-orphan")); err != nil {
		t.Fatal(err)
	}
	if _, err := openDiskStore(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("open without state = %v, want missing file error", err)
	}
	if _, err := initializeDiskStore(dir, nil); !errors.Is(err, errDiskStoreExists) {
		t.Fatalf("initialize without state = %v, want directory in use error", err)
	}
	if _, err := os.Lstat(statePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stat missing state after initialize = %v", err)
	}
}

func TestDiskStoreRequiresPrivateDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := initializeDiskStore(dir, nil); err == nil {
		t.Fatal("initialized storage in a directory with public permissions")
	}
	if _, err := os.Lstat(filepath.Join(dir, lockFileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stat lock in public directory = %v", err)
	}
}

func TestDiskStoreRejectsInvalidState(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*os.File) error
		want   error
	}{
		{
			name: "unknown version",
			change: func(f *os.File) error {
				_, err := f.WriteAt([]byte{0}, int64(len(stateMagic)))
				return err
			},
			want: errDiskStoreCorrupt,
		},
		{
			name: "bad checksum",
			change: func(f *os.File) error {
				_, err := f.WriteAt([]byte{'X'}, int64(headerSize))
				return err
			},
			want: errDiskStoreCorrupt,
		},
		{
			name:   "truncated",
			change: func(f *os.File) error { return f.Truncate(int64(headerSize - 1)) },
			want:   errDiskStoreCorrupt,
		},
		{
			name:   "oversize",
			change: func(f *os.File) error { return f.Truncate(maxStateSize + 1) },
			want:   errDiskStoreTooLarge,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			initializedStore(t, dir)
			file, err := os.OpenFile(filepath.Join(dir, stateFileName), os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if err := test.change(file); err != nil {
				t.Fatal(err)
			}
			if _, err := openDiskStore(dir); !errors.Is(err, test.want) {
				t.Fatalf("open = %v, want %v", err, test.want)
			}
		})
	}
}

func TestDiskStoreDoesNotWriteRejectedUpdate(t *testing.T) {
	store := initializedStore(t, t.TempDir())
	rejected := errors.New("reject change")
	if err := store.update(func([]byte) ([]byte, error) { return []byte("different"), rejected }); !errors.Is(err, rejected) {
		t.Fatalf("rejected update = %v", err)
	}
	if err := store.update(func([]byte) ([]byte, error) {
		return make([]byte, maxStateSize-headerSize+1), nil
	}); !errors.Is(err, errDiskStoreTooLarge) {
		t.Fatalf("oversize update = %v", err)
	}
	assertState(t, store, "original")
}

func TestDiskStoreReportsUncertainDirectorySync(t *testing.T) {
	store := initializedStore(t, t.TempDir())
	err := store.withLock(false, func(directory *os.File) error {
		if err := directory.Close(); err != nil {
			return err
		}
		return store.commit(directory, []byte("replacement"))
	})
	if !errors.Is(err, errDiskStoreUncertain) {
		t.Fatalf("commit without directory sync = %v, want uncertainty", err)
	}
	reopened, err := openDiskStore(store.dir)
	if err != nil {
		t.Fatal(err)
	}
	assertState(t, reopened, "replacement")
}

func TestDiskStoreExcludesOtherProcessesAndRecovers(t *testing.T) {
	for _, test := range []struct {
		name  string
		kill  bool
		stage string
		want  string
	}{
		{name: "release after commit", stage: "before", want: "replacement"},
		{name: "exit before replacement", stage: "before", kill: true, want: "original"},
		{name: "exit before directory sync", stage: "after", kill: true, want: "replacement"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			store := initializedStore(t, dir)
			child, release := startDiskStoreProcess(t, dir, test.stage)
			if err := store.update(func([]byte) ([]byte, error) {
				t.Error("callback ran while another process held the lock")
				return nil, nil
			}); !errors.Is(err, errDiskStoreBusy) {
				t.Fatalf("concurrent update = %v, want busy error", err)
			}
			if test.kill {
				if err := child.Process.Kill(); err != nil {
					t.Fatal(err)
				}
				if err := child.Wait(); err == nil {
					t.Fatal("terminated writer exited successfully")
				}
			} else {
				if _, err := release.Write([]byte{1}); err != nil {
					t.Fatal(err)
				}
				if err := child.Wait(); err != nil {
					t.Fatal(err)
				}
			}
			reopened, err := openDiskStore(dir)
			if err != nil {
				t.Fatal(err)
			}
			assertState(t, reopened, test.want)
			if err := reopened.update(func(current []byte) ([]byte, error) {
				return append(current, "-next"...), nil
			}); err != nil {
				t.Fatal(err)
			}
			assertState(t, store, test.want+"-next")
		})
	}
}

func TestDiskStoreProcess(t *testing.T) {
	dir := os.Getenv("VDC_STORE_TEST_DIR")
	if dir == "" {
		return
	}
	store, err := openDiskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	waitForParent := func() error {
		if _, err := fmt.Fprintln(os.Stdout, "locked"); err != nil {
			return err
		}
		var signal [1]byte
		_, err := io.ReadFull(os.Stdin, signal[:])
		return err
	}
	if os.Getenv("VDC_STORE_TEST_STAGE") == "before" {
		err = store.update(func([]byte) ([]byte, error) {
			return []byte("replacement"), waitForParent()
		})
	} else {
		err = store.withLock(false, func(directory *os.File) error {
			if err := store.replace([]byte("replacement")); err != nil {
				return err
			}
			if err := waitForParent(); err != nil {
				return err
			}
			return store.confirmDirectory(directory)
		})
	}
	if err != nil {
		t.Fatal(err)
	}
}

func startDiskStoreProcess(t *testing.T, dir, stage string) (*exec.Cmd, io.WriteCloser) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDiskStoreProcess$")
	cmd.Env = append(os.Environ(), "VDC_STORE_TEST_DIR="+dir, "VDC_STORE_TEST_STAGE="+stage)
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	line, err := bufio.NewReader(output).ReadString('\n')
	if err != nil || line != "locked\n" {
		t.Fatalf("subprocess did not acquire the store lock: %q, %v", line, err)
	}
	return cmd, input
}

func initializedStore(t *testing.T, dir string) *diskStore {
	t.Helper()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := initializeDiskStore(dir, []byte("original"))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func assertState(t *testing.T, store *diskStore, want string) {
	t.Helper()
	got, err := store.read()
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("state = %q, want %q", got, want)
	}
}
