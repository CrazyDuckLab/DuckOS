// wifi/store.go: durable topology persistence for the Wi-Fi module.
//
// The configured AP plan survives Agent restarts and host reboots in
// the Agent state directory. The file is small, schema-versioned and
// written atomically (temporary file in the same directory, fsync,
// rename). A file that fails to parse is refused — never silently
// adopted as empty and never silently overwritten: the operator's
// configured plan cannot be destroyed by a partial write.
package wifi

import (
	"errors"
	"fmt"
	"github.com/CrazyDuckLab/DuckOS/internal/privatefile"
	"os"
	"path/filepath"
)

// TopologyFileName is the persisted topology file inside the Agent
// state directory.
const TopologyFileName = "wifi-topology.json"

// MaxTopologyFileBytes bounds the on-disk file. EncodeTopology caps
// the payload at MaxTopologyBytes; the file cap is intentionally a
// little larger so an oversized-but-valid payload fails at encode
// time with the precise reason.
const MaxTopologyFileBytes = MaxTopologyBytes + 4096

// ErrTopologyCorrupt marks a persisted file that exists but cannot be
// parsed or fails validation. Callers must refuse to proceed rather
// than reset to an empty plan.
var ErrTopologyCorrupt = errors.New("wifi: persisted topology is corrupt")

// StateDir reports whether dir is a safe persistence directory: it
// exists, is a real directory and is not group/world writable. The
// Agent state directory is root-owned 0700 in production; the check
// is defensive so a misconfigured deployment fails loudly.
func StateDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("wifi: state directory is unavailable: %w", err)
	}
	if !info.IsDir() {
		return errors.New("wifi: state path is not a directory")
	}
	if info.Mode().Perm()&0022 != 0 {
		return errors.New("wifi: state directory is group/world writable")
	}
	return nil
}

// TopologyPath returns the persisted topology file path.
func TopologyPath(dir string) string { return filepath.Join(dir, TopologyFileName) }

// SaveTopology atomically persists the topology. The write is
// validated first: a plan that fails Valid() never reaches the disk.
func SaveTopology(dir string, t Topology) error {
	if err := StateDir(dir); err != nil {
		return err
	}
	if _, err := LoadTopology(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	data, err := EncodeTopology(t)
	if err != nil {
		return err
	}
	if len(data) > MaxTopologyFileBytes {
		return errors.New("wifi: topology file exceeds limit")
	}
	return atomicWrite(TopologyPath(dir), data, 0600)
}

// LoadTopology reads the persisted topology. A missing file returns
// (Topology{}, os.ErrNotExist) so the caller can distinguish "never
// configured" from "configured but unreadable". A present but invalid
// file returns ErrTopologyCorrupt wrapped with the reason.
func LoadTopology(dir string) (Topology, error) {
	path := TopologyPath(dir)
	raw, err := privatefile.Read(path, MaxTopologyFileBytes)
	if err != nil {
		return Topology{}, err
	}
	if len(raw) > MaxTopologyFileBytes {
		return Topology{}, fmt.Errorf("%w: file exceeds %d bytes", ErrTopologyCorrupt, MaxTopologyFileBytes)
	}
	t, err := ParseTopology(raw)
	if err != nil {
		return Topology{}, fmt.Errorf("%w: %v", ErrTopologyCorrupt, err)
	}
	return t, nil
}

// atomicWrite writes data to path via a same-directory temporary file
// with fsync and rename. On failure the previous file content is
// untouched.
func atomicWrite(path string, data []byte, mode os.FileMode) error {
	return privatefile.Write(path, data, MaxTopologyFileBytes)
}
