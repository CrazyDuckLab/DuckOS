package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/upgrade"
)

// The optional integration test runs against a pinned release archive with
// a disposable signing key. It never uses an operator's signing credentials.
func TestReleaseArchive(t *testing.T) {
	name := os.Getenv("DUCK_PACK_TEST_ARCHIVE")
	if name == "" {
		t.Skip("set DUCK_PACK_TEST_ARCHIVE, DUCK_PACK_TEST_SHA256 and DUCK_PACK_TEST_COMMIT for a real archive")
	}
	m := regexp.MustCompile(`^duckos-(v[0-9.]+)-linux-(amd64|arm64|armv7)\.tar\.gz$`).FindStringSubmatch(filepath.Base(name))
	if m == nil {
		t.Fatal("invalid release filename")
	}
	o := testOptions(t, m[2])
	o.archive, o.digest, o.commit = name, os.Getenv("DUCK_PACK_TEST_SHA256"), os.Getenv("DUCK_PACK_TEST_COMMIT")
	o.to, o.from = m[1], m[1]
	verifyRoundTrip(t, o)
}

func testOptions(t *testing.T, arch string) options {
	t.Helper()
	dir := t.TempDir()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(priv)
	o := options{archive: filepath.Join(dir, "input.tar.gz"), commit: strings.Repeat("a", 40), from: "v1.0.2", to: "v1.0.3", arch: arch,
		seed: filepath.Join(dir, "test-seed"), public: hex.EncodeToString(pub), out: filepath.Join(dir, "output.duck")}
	if err := os.WriteFile(o.seed, priv.Seed(), 0600); err != nil {
		t.Fatal(err)
	}
	return o
}

func read(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func verifyRoundTrip(t *testing.T, o options) {
	t.Helper()
	hash, err := pack(o)
	if err != nil {
		t.Fatal(err)
	}
	raw := read(t, o.out)
	if digest(raw) != hash {
		t.Fatal("wrong output digest")
	}
	pub, _ := hex.DecodeString(o.public)
	verifier := upgrade.Ed25519Verifier{Public: pub}
	pkg, err := upgrade.Decode(raw, verifier)
	if err != nil {
		t.Fatal(err)
	}
	if pkg.Manifest.Architecture != targets[o.arch].goarch || pkg.Manifest.TargetVersion != o.to || pkg.Manifest.SourceVersion != o.from || pkg.Manifest.InputSchema != 1 || pkg.Manifest.OutputSchema != 1 {
		t.Fatal("wrong signed identity")
	}
	original, err := readArchive(o)
	if err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(pkg.Payload))
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(tr)
		if err != nil || h.Typeflag != tar.TypeReg || h.Mode != installedMode(h.Name) || len(body) == 0 || !bytes.Equal(body, original.files[h.Name]) {
			t.Fatalf("unexpected file %s: %v", h.Name, err)
		}
		delete(original.files, h.Name)
	}
	if len(original.files) != 0 {
		t.Fatal("incomplete package")
	}
	if _, err := io.Copy(io.Discard, gz); err != nil {
		t.Fatal(err)
	}
	if _, err := pack(o); err == nil {
		t.Fatal("overwrote output")
	}
	if err := publish(o.out, []byte("replacement")); err == nil || digest(read(t, o.out)) != hash {
		t.Fatal("overwrote existing output during publish")
	}
	raw[upgrade.HeaderLen] ^= 1
	if _, err := upgrade.Decode(raw, verifier); err == nil {
		t.Fatal("signature change accepted")
	}
	raw[upgrade.HeaderLen] ^= 1
	raw[len(raw)-1] ^= 1
	if _, err := upgrade.Decode(raw, verifier); err == nil {
		t.Fatal("payload change accepted")
	}
	t.Logf("verified %s %s, %d bytes", o.to, o.arch, len(raw))
}

func fixture(t *testing.T, o *options, mutate func(map[string][]byte)) {
	t.Helper()
	const epoch = 1797987612
	files := map[string][]byte{}
	target := targets[o.arch]
	for _, name := range strings.Fields(inventory + " xray-core/" + target.xray) {
		files[name] = []byte("fixture\n")
		if strings.HasPrefix(name, "bin/") || name == "xray-core/"+target.xray {
			data := make([]byte, 64)
			copy(data, "\x7fELF")
			data[4], data[5] = target.class, 1
			binary.LittleEndian.PutUint16(data[18:20], target.machine)
			files[name] = data
		}
	}
	xr := digest(files["xray-core/"+target.xray])
	files["install.sh"] = []byte("'" + o.arch + ":" + target.xray + ":" + xr + "'")
	files["xray-core/XRAY_CORE_SHA256SUMS"] = []byte(xr + "  " + target.xray + "\n")
	for _, name := range []string{"duck-api", "duck-agent"} {
		files["systemd/"+name+".service"] = []byte("ExecStart=/bin/" + name + " --environment production\n")
	}
	files["VERSION"] = []byte(o.to + "\n")
	meta, err := json.MarshalIndent(buildInfo{Version: o.to, Commit: o.commit, Target: "linux/" + o.arch, GoVersion: "go1.27.5", NodeVersion: "v24.20.0", SourceDateEpoch: epoch, Kind: "release"}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	files["BUILD-INFO.json"] = append(meta, '\n')
	sums := func() {
		names := []string{}
		for n := range files {
			if n != "SHA256SUMS" {
				names = append(names, n)
			}
		}
		sort.Strings(names)
		var text strings.Builder
		for _, n := range names {
			fmt.Fprintf(&text, "%s  %s\n", digest(files[n]), n)
		}
		files["SHA256SUMS"] = []byte(text.String())
	}
	sums()
	if mutate != nil {
		mutate(files)
		if files["SHA256SUMS"] == nil {
			sums()
		}
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, dir := range []string{"", "bin/", "web/", "systemd/", "xray-core/"} {
		if err := tw.WriteHeader(&tar.Header{Name: "duckos-" + o.to + "/" + dir, Typeflag: tar.TypeDir, Mode: 0755, ModTime: time.Unix(epoch, 0)}); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range files {
		if err := tw.WriteHeader(&tar.Header{Name: "duckos-" + o.to + "/" + name, Typeflag: tar.TypeReg, Mode: installedMode(name), Size: int64(len(data)), ModTime: time.Unix(epoch, 0)}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(o.archive, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	o.digest = digest(buf.Bytes())
}

func TestRoundTripAndDeterminism(t *testing.T) {
	for arch := range targets {
		t.Run(arch, func(t *testing.T) {
			o := testOptions(t, arch)
			fixture(t, &o, nil)
			verifyRoundTrip(t, o)
			first := read(t, o.out)
			o.out += ".second.duck"
			if _, err := pack(o); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(first, read(t, o.out)) {
				t.Fatal("non-deterministic output")
			}
		})
	}
}

func TestRejectInvalidInputs(t *testing.T) {
	for label, change := range map[string]func(*options){
		"archive-digest":      func(o *options) { o.digest = strings.Repeat("0", 64) },
		"wrong-commit":        func(o *options) { o.commit = strings.Repeat("b", 40) },
		"wrong-target":        func(o *options) { o.arch = "arm64" },
		"wrong-version":       func(o *options) { o.to = "v1.0.4" },
		"downgrade":           func(o *options) { o.from = "v1.0.4" },
		"public-key-required": func(o *options) { o.public = "" },
		"wrong-key":           func(o *options) { o.public = strings.Repeat("0", 64) },
	} {
		t.Run(label, func(t *testing.T) {
			o := testOptions(t, "amd64")
			fixture(t, &o, nil)
			change(&o)
			if _, err := pack(o); err == nil {
				t.Fatal("invalid input accepted")
			}
			if _, err := os.Lstat(o.out); !os.IsNotExist(err) {
				t.Fatal("unexpected output")
			}
		})
	}
}

func TestRejectModifiedArchive(t *testing.T) {
	for label, mutate := range map[string]func(map[string][]byte){
		"unlisted":        func(f map[string][]byte) { f["web/surprise"] = []byte("unexpected") },
		"traversal":       func(f map[string][]byte) { f["web/../surprise"] = []byte("unexpected"); delete(f, "SHA256SUMS") },
		"missing-runtime": func(f map[string][]byte) { delete(f, "bin/duck-api"); delete(f, "SHA256SUMS") },
		"checksum":        func(f map[string][]byte) { f["web/index.html"] = []byte("other") },
		"duplicate":       func(f map[string][]byte) { f["SHA256SUMS"] = bytes.Repeat(f["SHA256SUMS"], 2) },
		"bad-elf":         func(f map[string][]byte) { f["bin/duck-api"][4] = 1; delete(f, "SHA256SUMS") },
		"wrong-kind": func(f map[string][]byte) {
			f["BUILD-INFO.json"] = bytes.ReplaceAll(f["BUILD-INFO.json"], []byte("release"), []byte("internal-development"))
			delete(f, "SHA256SUMS")
		},
		"dirty": func(f map[string][]byte) {
			f["BUILD-INFO.json"] = bytes.ReplaceAll(f["BUILD-INFO.json"], []byte("false"), []byte("true"))
			delete(f, "SHA256SUMS")
		},
		"missing-dirty": func(f map[string][]byte) {
			f["BUILD-INFO.json"] = bytes.ReplaceAll(f["BUILD-INFO.json"], []byte("  \"dirty\": false,\n"), nil)
			delete(f, "SHA256SUMS")
		},
		"bad-xray": func(f map[string][]byte) { f["xray-core/Xray-linux-64"][42]++; delete(f, "SHA256SUMS") },
	} {
		t.Run(label, func(t *testing.T) {
			o := testOptions(t, "amd64")
			fixture(t, &o, mutate)
			if _, err := readArchive(o); err == nil {
				t.Fatal("modified release accepted")
			}
		})
	}
}

func TestRefuseUnsafeSeed(t *testing.T) {
	for _, kind := range []string{"mode", "symlink", "hardlink", "short", "long", "checkout"} {
		t.Run(kind, func(t *testing.T) {
			o := testOptions(t, "amd64")
			var err error
			switch kind {
			case "mode":
				err = os.Chmod(o.seed, 0644)
			case "symlink":
				err = os.Symlink(o.seed, o.seed+".link")
				o.seed += ".link"
			case "hardlink":
				err = os.Link(o.seed, o.seed+".link")
			case "short":
				err = os.Truncate(o.seed, 31)
			case "long":
				err = os.Truncate(o.seed, 33)
			case "checkout":
				err = os.Mkdir(filepath.Join(filepath.Dir(o.seed), ".git"), 0700)
			}
			if err != nil {
				t.Fatal(err)
			}
			pub, _ := hex.DecodeString(o.public)
			if _, err := sign(o.seed, pub, []byte("test")); err == nil {
				t.Fatal("unsafe seed accepted")
			}
		})
	}
}
