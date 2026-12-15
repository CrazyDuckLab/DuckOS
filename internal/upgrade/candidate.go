package upgrade

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

func ownedDirectory(dir string, mode os.FileMode) error {
	if err := os.MkdirAll(dir, mode); err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || resolved != dir {
		return errors.New("upgrade: symlink in trusted root")
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || !ok || int(owner.Uid) != os.Geteuid() || info.Mode().Perm()&0022 != 0 {
		return errors.New("upgrade: unsafe trusted directory")
	}
	return nil
}

// Incoming signed packages remain subject to the existing store/IPC caps.
// Bound each expanded file to the same 64 MiB budget the stage upload uses,
// and stream the archive instead of materialising it in memory.
const maxReleaseFileBytes int64 = 64 << 20

func walkPayload(pkg *Package, visit func(string, []byte, os.FileMode) error) error {
	return walkPayloadBounded(pkg, MaxPayloadBytes, maxReleaseFileBytes, visit)
}

// discardExpectZero drains the reader verifying every byte is zero:
// the only bytes permitted after tar EOF are the archive's own zero
// padding. A nonzero suffix is content the signature covers but the
// archive contract does not define, so it is refused.
func discardExpectZero(r io.Reader) error {
	buf := make([]byte, 32<<10)
	for {
		n, err := r.Read(buf)
		for _, b := range buf[:n] {
			if b != 0 {
				return errors.New("upgrade: nonzero bytes after end of archive")
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// walkPayloadBounded walks a plain or single-stream-gzip tar payload. The
// expanded size is bounded (headers and padding included, via a LimitedReader
// so overflow is proven without allocating the archive), each declared file is
// bounded before its body is read, the gzip CRC/trailer is verified on EOF,
// and trailing bytes after the archive are refused so the signed bytes map
// exactly to what is staged. Released file modes are derived from the tar
// header: the executable bit is preserved, set-id and writable bits never are.
func walkPayloadBounded(pkg *Package, maxExpanded, maxFile int64, visit func(string, []byte, os.FileMode) error) error {
	compressed := bytes.NewReader(pkg.Payload)
	var input io.Reader = compressed
	var gz *gzip.Reader
	if bytes.HasPrefix(pkg.Payload, []byte{0x1f, 0x8b}) {
		var err error
		gz, err = gzip.NewReader(compressed)
		if err != nil {
			return err
		}
		defer gz.Close()
		gz.Multistream(false)
		input = gz
	}
	// Include tar headers/padding in the expansion bound. The extra byte
	// proves overflow without allocating an expanded archive in memory.
	bounded := &io.LimitedReader{R: input, N: maxExpanded + 1}
	r := tar.NewReader(bounded)
	seen := map[string]bool{}
	var size int64
	for count := 0; ; count++ {
		h, err := r.Next()
		if err == io.EOF {
			// The decoded stream after tar EOF may only carry tar's own
			// zero padding: any nonzero byte is content outside the
			// archive, which contradicts the complete-payload contract
			// (UR-007). Reading the remainder through the gzip reader
			// also verifies its CRC and trailer.
			if err := discardExpectZero(bounded); err != nil {
				return err
			}
			if bounded.N == 0 {
				return errors.New("upgrade: expanded payload too large")
			}
			if gz != nil && compressed.Len() != 0 {
				return errors.New("upgrade: trailing compressed payload")
			}
			break
		}
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(h.Name, "/")
		if count >= 10000 || name == "" || path.Clean(name) != name || strings.HasPrefix(name, "/") || name == ".." || strings.HasPrefix(name, "../") || strings.Contains(name, "\\") || seen[name] {
			return errors.New("upgrade: invalid archive path")
		}
		seen[name] = true
		if h.Typeflag == tar.TypeDir {
			continue
		}
		if h.Typeflag != tar.TypeReg || h.Size < 0 || h.Size > maxFile {
			return errors.New("upgrade: unsupported archive entry")
		}
		size += h.Size
		if size > maxExpanded {
			return errors.New("upgrade: expanded payload too large")
		}
		b, err := io.ReadAll(io.LimitReader(r, h.Size+1))
		if err != nil || int64(len(b)) != h.Size {
			return errors.New("upgrade: incomplete archive file")
		}
		mode := os.FileMode(0644)
		// Preserve executable files, without propagating set-id or
		// writable bits. API/Agent retain the legacy executable default
		// for older signed packages.
		if h.Mode&0111 != 0 || name == "bin/duck-agent" || name == "bin/duck-api" {
			mode = 0755
		}
		if err := visit(name, b, mode); err != nil {
			return err
		}
	}
	for _, name := range []string{"bin/duck-agent", "bin/duck-api", "BUILD-INFO.json"} {
		if !seen[name] {
			return errors.New("upgrade: required release artifact missing")
		}
	}
	return nil
}

func (s *Supervisor) prepare(id string, pkg *Package) error {
	if !validStoredReleaseID(id) {
		return errors.New("upgrade: invalid release identity")
	}
	dest := filepath.Join(s.root, "releases", id)
	if _, err := os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
		return errors.New("upgrade: prepared release already exists")
	}
	tmp, err := os.MkdirTemp(filepath.Join(s.root, "releases"), ".candidate-")
	if err != nil {
		return err
	}
	// Only this newly-created staging tree may be discarded on failure.
	defer os.RemoveAll(tmp)
	err = walkPayload(pkg, func(name string, b []byte, mode os.FileMode) error {
		file := filepath.Join(tmp, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			return err
		}
		if name == "bin/duck-agent" || name == "bin/duck-api" {
			if len(b) < 4 || !bytes.Equal(b[:4], []byte{0x7f, 'E', 'L', 'F'}) {
				return errors.New("upgrade: native ELF executable required")
			}
		}
		f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		defer f.Close()
		if _, err = f.Write(b); err != nil {
			return err
		}
		// The supervisor runs with UMask=0077; published release files must
		// still be accessible to the unprivileged API service after the
		// atomic switch, so the derived mode is applied explicitly.
		if err := f.Chmod(mode); err != nil {
			return err
		}
		return f.Sync()
	})
	if err != nil {
		return err
	}
	build, err := readBuild(tmp, pkg)
	if err != nil {
		return err
	}
	if err := nativeBuildProbe(tmp, build); err != nil {
		return err
	}
	if err := filepath.WalkDir(tmp, func(p string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() {
			// MkdirAll modes are umask-shaped; published directories must
			// stay traversable for the unprivileged API service.
			if err := os.Chmod(p, 0755); err != nil {
				return err
			}
			return syncReleaseDir(p)
		}
		return nil
	}); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0755); err != nil {
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		return err
	}
	return syncReleaseDir(filepath.Dir(dest))
}

func readBuild(dir string, pkg *Package) (BuildIdentity, error) {
	var b BuildIdentity
	raw, err := os.ReadFile(filepath.Join(dir, "BUILD-INFO.json"))
	if err != nil || len(raw) > 65536 {
		return b, errors.New("upgrade: invalid build identity")
	}
	if json.Unmarshal(raw, &b) != nil || b.Version != pkg.Manifest.TargetVersion || b.Target != "linux/"+archForTarget(pkg.Manifest.Architecture) || !regexp.MustCompile(`^[a-f0-9]{40}$`).MatchString(b.Commit) {
		return b, errors.New("upgrade: signed build identity mismatch")
	}
	return b, nil
}

// archForTarget maps a runtime.GOARCH value to the canonical DuckOS
// BUILD-INFO "target" arch suffix. Only GOARCH values that disagree
// with the public target naming need an entry. Add new mappings here
// when supporting a new CPU architecture with a divergent GOARCH.
func archForTarget(goarch string) string {
	switch goarch {
	case "arm":
		return "armv7"
	default:
		return goarch
	}
}

type boundedOutput struct{ bytes.Buffer }

func (b *boundedOutput) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 4096 {
		return 0, errors.New("upgrade: native output exceeds limit")
	}
	return b.Buffer.Write(p)
}

func nativeBuildProbe(dir string, build BuildIdentity) error {
	for _, name := range []string{"duck-agent", "duck-api"} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		cmd := exec.CommandContext(ctx, filepath.Join(dir, "bin", name), "--version")
		cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C"}
		cmd.WaitDelay = time.Second
		var output boundedOutput
		cmd.Stdout = &output
		cmd.Stderr = io.Discard
		err := cmd.Run()
		cancel()
		if err != nil || strings.TrimSpace(output.String()) != fmt.Sprintf("DuckOS %s (%s)", build.Version, build.Commit) {
			return errors.New("upgrade: native executable/build verification failed")
		}
	}
	return nil
}

func (s *Supervisor) verifiedBuild(id string) (BuildIdentity, error) {
	if err := s.store.VerifyFingerprint(id); err != nil {
		return BuildIdentity{}, err
	}
	raw, err := s.store.ReadPayload(id)
	if err != nil {
		return BuildIdentity{}, err
	}
	pkg, err := Decode(raw, multiKeyVerifier(s.o.keys))
	if err != nil {
		return BuildIdentity{}, err
	}
	dir := filepath.Join(s.root, "releases", id)
	if err := ownedDirectory(dir, 0755); err != nil {
		return BuildIdentity{}, err
	}
	err = walkPayload(pkg, func(name string, want []byte, mode os.FileMode) error {
		full := filepath.Join(dir, filepath.FromSlash(name))
		resolved, err := filepath.EvalSymlinks(full)
		if err != nil || resolved != full {
			return errors.New("upgrade: release path changed")
		}
		f, err := os.Open(full)
		if err != nil {
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(want)) || info.Mode().Perm() != mode {
			return errors.New("upgrade: release file changed")
		}
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return err
		}
		expected := sha256.Sum256(want)
		if !bytes.Equal(h.Sum(nil), expected[:]) {
			return errors.New("upgrade: release digest changed")
		}
		return nil
	})
	if err != nil {
		return BuildIdentity{}, err
	}
	return readBuild(dir, pkg)
}
