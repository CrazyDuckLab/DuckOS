package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

type target struct {
	goarch, xray string
	class        byte
	machine      uint16
}

var targets = map[string]target{
	"amd64": {"amd64", "Xray-linux-64", 2, 62},
	"arm64": {"arm64", "Xray-linux-arm64-v8a", 2, 183},
	"armv7": {"arm", "Xray-linux-arm32-v7a", 1, 40},
}

// Mirrors the required file inventory in scripts/install.sh. The web assets
// are content-addressed, so their exact names come from the pinned archive.
const inventory = `VERSION BUILD-INFO.json LICENSE COPYRIGHT.md install.sh
bin/duck bin/duck-api bin/duck-agent bin/duck-updater bin/duck-restore
bin/duck-frr-launcher bin/duck-wg-launcher bin/duck-nft-launcher
bin/duck-route-launcher bin/duck-tc-launcher bin/duck-link-launcher
systemd/duck-restore.service systemd/duck-updater.service systemd/duck-api.service
systemd/duck-agent.service systemd/duck-dnsmasq.service systemd/duck-hostapd.service
systemd/duck-network-recover.service systemd/duck-frr-launcher.service
systemd/duck-wg-launcher.service systemd/duck-nft-launcher.service
systemd/duck-route-launcher.service systemd/duck-tc-launcher.service
systemd/duck-link-launcher.service web/index.html
xray-core/XRAY_CORE_VERSION xray-core/XRAY_CORE_LICENSE xray-core/XRAY_CORE_SHA256SUMS`

type buildInfo struct {
	Version         string `json:"version"`
	Commit          string `json:"commit"`
	Dirty           bool   `json:"dirty"`
	Target          string `json:"target"`
	GoVersion       string `json:"goVersion"`
	NodeVersion     string `json:"nodeVersion"`
	SourceDateEpoch int64  `json:"sourceDateEpoch"`
	Kind            string `json:"kind"`
}
type archive struct {
	files        map[string][]byte
	total, epoch int64
}

func installedMode(name string) int64 {
	if name == "install.sh" || strings.HasPrefix(name, "bin/") || strings.HasPrefix(name, "xray-core/Xray-linux-") {
		return 0755
	}
	return 0644
}

func readArchive(o options) (*archive, error) {
	st, err := os.Lstat(o.archive)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > 64<<20 {
		return nil, errors.New("expected a regular release archive up to 64 MiB")
	}
	f, err := os.Open(o.archive)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, (64<<20)+1))
	if err != nil || int64(len(raw)) != st.Size() || digest(raw) != o.digest {
		return nil, errors.New("archive SHA-256 or size mismatch")
	}
	// Parse exactly the bytes whose digest matched the independent pin.
	src := bytes.NewReader(raw)
	gz, err := gzip.NewReader(src)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	gz.Multistream(false)
	stream := &io.LimitedReader{R: gz, N: (260 << 20) + 1}
	tr := tar.NewReader(stream)
	a := &archive{files: make(map[string][]byte)}
	root := "duckos-" + o.to
	dirs := map[string]bool{}
	safe := regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)
	for count := 0; ; count++ {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if count >= 1024 || h.Linkname != "" || h.Uid != 0 || h.Gid != 0 || len(h.PAXRecords) != 0 {
			return nil, errors.New("unexpected archive metadata or entry count")
		}
		if count == 0 {
			if h.Typeflag != tar.TypeDir || strings.TrimSuffix(h.Name, "/") != root || h.Size != 0 {
				return nil, errors.New("wrong release root")
			}
			a.epoch = h.ModTime.Unix()
			dirs["."] = true
			continue
		}
		name, ok := strings.CutPrefix(h.Name, root+"/")
		if h.Typeflag == tar.TypeDir {
			name = strings.TrimSuffix(name, "/")
		}
		if !ok || !fs.ValidPath(name) || !safe.MatchString(name) || strings.Contains(name, "/.") || !dirs[path.Dir(name)] || dirs[name] || a.files[name] != nil || h.ModTime.Unix() != a.epoch {
			return nil, errors.New("unexpected, duplicate or unsafe entry")
		}
		if h.Typeflag == tar.TypeDir {
			if !(name == "bin" || name == "systemd" || name == "xray-core" || name == "web" || strings.HasPrefix(name, "web/")) || h.Size != 0 || h.Mode != 0755 {
				return nil, errors.New("unexpected directory")
			}
			dirs[name] = true
			continue
		}
		if h.Typeflag != tar.TypeReg || h.Mode != installedMode(name) || h.Size <= 0 || h.Size > 64<<20 || len(a.files) >= 513 || a.total+h.Size > 256<<20 {
			return nil, fmt.Errorf("unsafe file, incorrect mode or size limit exceeded: %s", name)
		}
		data, err := io.ReadAll(tr)
		if err != nil || int64(len(data)) != h.Size {
			return nil, errors.New("truncated release file")
		}
		a.files[name] = data
		a.total += h.Size
	}
	// Consume gzip CRC and reject concatenated streams and data after tar EOF.
	tail, err := io.ReadAll(io.LimitReader(stream, 1<<20))
	if err != nil || stream.N == 0 || len(tail) >= 1<<20 || len(bytes.Trim(tail, "\x00")) != 0 || src.Len() != 0 {
		return nil, errors.New("invalid or trailing archive data")
	}
	if err := a.check(o); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *archive) check(o options) error {
	t := targets[o.arch]
	required := strings.Fields(inventory + " xray-core/" + t.xray)
	allowed := map[string]bool{"SHA256SUMS": true}
	for _, name := range required {
		if len(a.files[name]) == 0 {
			return fmt.Errorf("missing required file: %s", name)
		}
		allowed[name] = true
	}
	sums := a.files["SHA256SUMS"]
	if len(sums) == 0 || len(sums) > 128<<10 || sums[len(sums)-1] != '\n' {
		return errors.New("missing or malformed SHA256SUMS")
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(string(sums[:len(sums)-1]), "\n") {
		hash, name, ok := strings.Cut(line, "  ")
		if !ok || name == "SHA256SUMS" || seen[name] || a.files[name] == nil || (!allowed[name] && !strings.HasPrefix(name, "web/")) || digest(a.files[name]) != hash {
			return errors.New("invalid, duplicate, unexpected or mismatched SHA256SUMS entry")
		}
		seen[name] = true
	}
	if len(seen)+1 != len(a.files) {
		return errors.New("unlisted file in archive")
	}
	var b buildInfo
	raw := a.files["BUILD-INFO.json"]
	if len(raw) > 4096 || json.Unmarshal(raw, &b) != nil {
		return errors.New("invalid BUILD-INFO.json")
	}
	// The installer requires the exact manifest.mjs layout. Re-encoding also
	// rejects duplicate fields and omitted zero-valued fields such as dirty.
	canonical, err := json.MarshalIndent(b, "", "  ")
	if err != nil || !bytes.Equal(append(canonical, '\n'), raw) || b.Version != o.to || b.Commit != o.commit || b.Dirty || b.Kind != "release" || b.Target != "linux/"+o.arch ||
		b.SourceDateEpoch <= 0 || b.SourceDateEpoch != a.epoch || string(a.files["VERSION"]) != o.to+"\n" ||
		!regexp.MustCompile(`^go[0-9]+\.[0-9]+\.[0-9]+$`).MatchString(b.GoVersion) || !regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`).MatchString(b.NodeVersion) {
		return errors.New("release identity mismatch in BUILD-INFO.json or VERSION")
	}
	for name, data := range a.files {
		if strings.HasPrefix(name, "bin/") || name == "xray-core/"+t.xray {
			if len(data) < 20 || string(data[:4]) != "\x7fELF" || data[4] != t.class || data[5] != 1 || binary.LittleEndian.Uint16(data[18:20]) != t.machine {
				return fmt.Errorf("ELF target mismatch: %s", name)
			}
		}
	}
	xr := digest(a.files["xray-core/"+t.xray])
	if !bytes.Contains(a.files["install.sh"], []byte("'"+o.arch+":"+t.xray+":"+xr+"'")) || string(a.files["xray-core/XRAY_CORE_SHA256SUMS"]) != xr+"  "+t.xray+"\n" {
		return errors.New("Xray digest mismatch")
	}
	production := regexp.MustCompile(`(?m)^ExecStart=.* --environment production( |$)`)
	for _, unit := range []string{"duck-api", "duck-agent"} {
		if !production.Match(a.files["systemd/"+unit+".service"]) {
			return errors.New("non-production service unit")
		}
	}
	return nil
}

// The signed payload is a single gzip stream of regular files relative to
// the release root. Never run or extract anything from the input archive.
func (a *archive) payload() ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	names := make([]string, 0, len(a.files))
	for name := range a.files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		data := a.files[name]
		h := tar.Header{Name: name, Mode: installedMode(name), Size: int64(len(data)), ModTime: time.Unix(a.epoch, 0).UTC(), Typeflag: tar.TypeReg, Format: tar.FormatUSTAR}
		if err := tw.WriteHeader(&h); err != nil {
			return nil, err
		}
		if _, err := tw.Write(data); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
