// Package privatefile owns bounded, private documents for the radio and watchdog
// modules. Visibility after rename is distinguished from durable acknowledgement.
package privatefile

import (
	"errors"
	"fmt"
	"github.com/CrazyDuckLab/DuckOS/internal/persist"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

func Directory(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || info.Mode().Perm()&0022 != 0 || !ok || st.Uid != uint32(os.Geteuid()) {
		return errors.New("private state directory is unsafe")
	}
	return nil
}
func Read(path string, limit int) ([]byte, error) {
	if err := Directory(filepath.Dir(path)); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || info.Size() > int64(limit) || info.Mode().Perm()&0077 != 0 || !ok || st.Uid != uint32(os.Geteuid()) || st.Nlink != 1 {
		return nil, errors.New("private document is unsafe or oversized")
	}
	raw, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > limit {
		return nil, errors.New("private document exceeds bound")
	}
	return raw, nil
}
func Write(path string, data []byte, limit int) error { return write(path, data, limit, nil) }
func write(path string, data []byte, limit int, syncDir func(string) error) error {
	dir := filepath.Dir(path)
	if err := Directory(dir); err != nil {
		return err
	}
	if len(data) > limit {
		return errors.New("private document exceeds bound")
	}
	f, err := os.CreateTemp(dir, ".duck-private-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer func() { _ = f.Close(); _ = os.Remove(name) }()
	if err = f.Chmod(0600); err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(name, path); err != nil {
		return err
	}
	if syncDir == nil {
		syncDir = SyncDirectory
	}
	if err = syncDir(dir); err != nil {
		return fmt.Errorf("%w: private document directory", persist.ErrUncertain)
	}
	return nil
}
func SyncDirectory(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}
