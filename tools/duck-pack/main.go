// Command duck-pack signs a pinned DuckOS release for the local update supervisor.
// Supply the archive hash, source commit and trusted public key independently.
// Keep the private seed off the router and outside source checkouts.
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/upgrade"
)

type options struct {
	archive, digest, commit, from, to, arch, seed, public, out string
}

func main() {
	var o options
	flag.StringVar(&o.archive, "archive", "", "official release tar.gz")
	flag.StringVar(&o.digest, "sha256", "", "independently verified SHA-256 of tar.gz")
	flag.StringVar(&o.commit, "commit", "", "full commit of the target tag")
	flag.StringVar(&o.from, "from", "", "installed version, equal to -to for initial enrollment")
	flag.StringVar(&o.to, "to", "", "target release, e.g. v1.0.3")
	flag.StringVar(&o.arch, "arch", "", "release target: amd64, arm64 or armv7")
	flag.StringVar(&o.seed, "seed-file", "", "absolute path outside Git to a private 0600 file containing 32 raw Ed25519 seed bytes")
	flag.StringVar(&o.public, "public-key", "", "expected Ed25519 public key (64 hex digits)")
	flag.StringVar(&o.out, "out", "", "new .duck path (existing files are never replaced)")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	hash, err := pack(o)
	if err != nil {
		fmt.Fprintln(os.Stderr, "duck-pack:", err)
		os.Exit(1)
	}
	fmt.Printf("%s  %s\n", hash, o.out)
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func pack(o options) (string, error) {
	stable := regexp.MustCompile(`^v(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)
	if !stable.MatchString(o.from) || !stable.MatchString(o.to) || upgrade.CompareVersions(o.from, o.to) > 0 {
		return "", errors.New("expected stable -from and -to versions in ascending order or equal for enrollment")
	}
	if _, ok := targets[o.arch]; !ok {
		return "", errors.New("invalid -arch")
	}
	if o.archive == "" || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(o.digest) || !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(o.commit) {
		return "", errors.New("provide -archive, lowercase -sha256 and full -commit")
	}
	pub, err := hex.DecodeString(o.public)
	if err != nil || len(pub) != ed25519.PublicKeySize || !filepath.IsAbs(o.seed) {
		return "", errors.New("provide a pinned -public-key and absolute -seed-file path")
	}
	if filepath.Ext(o.out) != ".duck" {
		return "", errors.New("provide a new .duck output file")
	}
	if _, err := os.Lstat(o.out); !errors.Is(err, os.ErrNotExist) {
		return "", errors.New("output already exists or is inaccessible")
	}
	a, err := readArchive(o)
	if err != nil {
		return "", err
	}
	payload, err := a.payload()
	if err != nil {
		return "", err
	}
	m := upgrade.Manifest{
		Format: upgrade.FormatVer, Architecture: targets[o.arch].goarch,
		SourceVersion: o.from, TargetVersion: o.to, InputSchema: 1, OutputSchema: 1,
		RequiredSpace: a.total, ReserveSpace: 64 << 20,
		CreatedAt:        time.Unix(a.epoch, 0).UTC().Format(time.RFC3339),
		PayloadAlgorithm: "sha256", PayloadDigest: digest(payload), PayloadBytes: int64(len(payload)),
	}
	if err := m.Validate(); err != nil {
		return "", err
	}
	body, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	// Leave room inside the supervisor's 64 MiB JSON request limit for stage metadata.
	size := upgrade.HeaderLen + ed25519.SignatureSize + len(body) + len(payload)
	if base64.StdEncoding.EncodedLen(size)+4096 > 64<<20 {
		return "", errors.New("package too large for the stage endpoint")
	}
	signature, err := sign(o.seed, ed25519.PublicKey(pub), body)
	if err != nil {
		return "", err
	}
	header := upgrade.Header{Magic: upgrade.Magic, Format: upgrade.FormatVer, BodyBytes: int64(len(signature) + len(body))}
	raw := bytes.Join([][]byte{header.Marshal(), signature, body, payload}, nil)
	if _, err := upgrade.Decode(raw, upgrade.Ed25519Verifier{Public: pub}); err != nil {
		return "", fmt.Errorf("verifying signed package: %w", err)
	}
	if err := publish(o.out, raw); err != nil {
		return "", err
	}
	return digest(raw), nil
}

func sign(name string, pub ed25519.PublicKey, body []byte) ([]byte, error) {
	dir, err := filepath.EvalSymlinks(filepath.Dir(name))
	if err != nil {
		return nil, errors.New("private seed directory unavailable")
	}
	for p := dir; ; p = filepath.Dir(p) {
		if _, err := os.Lstat(filepath.Join(p, ".git")); !errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("keep the private seed outside source checkouts")
		}
		if p == filepath.Dir(p) {
			break
		}
	}
	fd, err := syscall.Open(filepath.Join(dir, filepath.Base(name)), syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK|syscall.O_RDONLY, 0)
	if err != nil {
		return nil, errors.New("cannot open private seed as a regular file")
	}
	f := os.NewFile(uintptr(fd), "signing seed")
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, errors.New("cannot check private seed file")
	}
	owner, ok := st.Sys().(*syscall.Stat_t)
	if !ok || owner.Uid != uint32(os.Geteuid()) || owner.Nlink != 1 || st.Mode() != 0600 || st.Size() != ed25519.SeedSize {
		return nil, errors.New("expected an owned, single-link, regular 0600 file containing exactly 32 seed bytes")
	}
	var seed [ed25519.SeedSize + 1]byte
	defer clear(seed[:])
	if n, err := io.ReadFull(f, seed[:]); n != ed25519.SeedSize || err != io.ErrUnexpectedEOF {
		return nil, errors.New("invalid seed length")
	}
	key := ed25519.NewKeyFromSeed(seed[:ed25519.SeedSize])
	defer clear(key)
	if !pub.Equal(key.Public()) {
		return nil, errors.New("private seed does not match the pinned public key")
	}
	return ed25519.Sign(key, body), nil
}

// Link publishes a complete file atomically and fails if another writer won.
func publish(name string, raw []byte) error {
	f, err := os.CreateTemp(filepath.Dir(name), ".duck-pack-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Link(f.Name(), name)
}
