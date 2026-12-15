package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/CrazyDuckLab/DuckOS/internal/persist"
)

const maxGuestDocument = 2 << 20

// Guest documents remain in their existing, single authoritative locations.
// This helper changes durability, not the schema or a backup/restore contract.
func writeGuestDocument(path string, data []byte) error {
	return writeGuestDocumentAt(path, data, nil)
}
func writeGuestDocumentAt(path string, data []byte, fault func(string) error) error {
	if len(data) > maxGuestDocument {
		return errors.New("guest state exceeds document limit")
	}
	stage := func(name string) error {
		if fault != nil {
			return fault(name)
		}
		return nil
	}
	tmp := path + ".tmp"
	// Exclusive creation never follows a stale symlink or truncates a hard link.
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	renamed := false
	defer func() {
		_ = f.Close()
		if !renamed {
			_ = os.Remove(tmp)
		}
	}()
	if err = stage("write"); err != nil {
		return err
	}
	if _, err = f.Write(append(append([]byte(nil), data...), '\n')); err != nil {
		return err
	}
	if err = stage("file-sync"); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = stage("close"); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = stage("rename"); err != nil {
		return err
	}
	if err = os.Rename(tmp, path); err != nil {
		return err
	}
	renamed = true
	if err = stage("directory-sync"); err == nil {
		err = syncGuestDirectory(filepath.Dir(path))
	}
	if err != nil {
		return fmt.Errorf("%w: guest document directory", persist.ErrUncertain)
	}
	return nil
}
func syncGuestDirectory(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	syncErr := d.Sync()
	closeErr := d.Close()
	return errors.Join(syncErr, closeErr)
}
func readGuestDocument(path string, value any) error {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > maxGuestDocument {
		return errors.New("guest state is not a bounded regular file")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxGuestDocument+1))
	if err != nil {
		return err
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || len(raw) > maxGuestDocument || raw[0] != '{' {
		return errors.New("guest state is not a bounded object")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err = dec.Decode(value); err != nil {
		return errors.New("guest state document is invalid")
	}
	if dec.Decode(new(any)) != io.EOF {
		return errors.New("guest state has trailing data")
	}
	if err = f.Sync(); err != nil {
		return err
	}
	return syncGuestDirectory(filepath.Dir(path))
}

// A killed pre-rename writer may leave only an uncommitted temporary file.
// Readers never promote it; restart may remove that regular temporary file.
func discardGuestTemporary(path string) error {
	tmp := path + ".tmp"
	info, err := os.Lstat(tmp)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("guest state temporary entry is not a regular file")
	}
	return os.Remove(tmp)
}
