// backup/envelope_test.go: build → load → restore round trip,
// corruption detection, bounds and the secret-material inventory
// policy.
package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func testSigner() (Signer, ed25519.PublicKey) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	return func(manifestJSON []byte) ([]byte, error) { return ed25519.Sign(priv, manifestJSON), nil }, pub
}

func sampleEntries() ([]Entry, map[string]Source) {
	files := map[string]string{
		"network/canonical/state.json":  `{"schemaVersion":1}`,
		"wifi/wifi-topology.json":       `{"schemaVersion":"1","aps":[]}`,
		"vault/records/0001.json":       `{"ciphertext":"…","revision":"a1"}`,
		"identity/identity/records.log": `{"op":"enroll"}`,
	}
	entries := make([]Entry, 0, len(files))
	sources := map[string]Source{}
	now := time.Now().UTC()
	for path, data := range files {
		e := Entry{
			Path:  path,
			Kind:  KindConfig,
			Size:  int64(len(data)),
			Mode:  0o600,
			MTime: now.Unix(),
			Owner: "duckos-agent",
		}
		if strings.HasPrefix(path, "vault/") {
			e.Kind = KindVault
		}
		if strings.HasPrefix(path, "identity/") {
			e.Kind = KindIdentity
		}
		d := sha256HexForTest([]byte(data))
		e.Digest = d
		entries = append(entries, e)
		dataCopy := data
		sources[path] = Source{Entry: e, Data: func() (io.Reader, error) {
			return bytes.NewReader([]byte(dataCopy)), nil
		}}
	}
	return entries, sources
}

func sha256HexForTest(b []byte) string { return sha256Sum(b) }

func writeTestFile(path, data string) error {
	return os.WriteFile(path, []byte(data), 0o600)
}

func symlinkTestFile(link, target string) error {
	return os.Symlink(target, link)
}

// tamperPayloadMember re-compresses the tar payload with one
// member's bytes flipped in place, keeping sizes identical so the
// digest check is the failure point (not the size check).
func tamperPayloadMember(t *testing.T, env *Envelope, path string) error {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(env.Payload))
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		if hdr.Name == path && len(data) > 0 {
			data[0] ^= 0xff
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if _, err := tw.Write(data); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gzw.Close(); err != nil {
		return err
	}
	env.Payload = buf.Bytes()
	return nil
}

func mustSource(t *testing.T, sources map[string]Source, path string) io.Reader {
	t.Helper()
	rd, err := sources[path].Data()
	if err != nil {
		t.Fatalf("source %q: %v", path, err)
	}
	return rd
}

func buildTestEnvelope(t *testing.T) (*Envelope, ed25519.PublicKey, Manifest) {
	t.Helper()
	entries, sources := sampleEntries()
	m, err := Build(entries, "host-test", "test-version", "rc4-test", "operator", time.Now().UTC())
	if err != nil {
		t.Fatalf("build manifest: %v", err)
	}
	signer, pub := testSigner()
	var buf bytes.Buffer
	if err := BuildEnvelope(m, signer, sources, &buf); err != nil {
		t.Fatalf("build envelope: %v", err)
	}
	env, err := LoadEnvelope(bytes.NewReader(buf.Bytes()), 0)
	if err != nil {
		t.Fatalf("load envelope: %v", err)
	}
	return env, pub, m
}

func TestEnvelopeRoundTripAndSignature(t *testing.T) {
	env, pub, m := buildTestEnvelope(t)
	if err := VerifyEnvelope(env, Ed25519Verifier{Public: pub}); err != nil {
		t.Fatalf("signature verify: %v", err)
	}
	if env.Manifest.HostID != m.HostID || len(env.Manifest.Entries) != 4 {
		t.Fatalf("manifest round trip mismatch: %+v", env.Manifest)
	}
	extracted, res, err := RestoreEnvelope(env, RestoreOptions{})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if res.Entries != 4 || res.TotalBytes == 0 {
		t.Fatalf("unexpected restore result: %+v", res)
	}
	byPath := map[string]ExtractedEntry{}
	for _, e := range extracted {
		byPath[e.Path] = e
	}
	if got := string(byPath["wifi/wifi-topology.json"].Data); got != `{"schemaVersion":"1","aps":[]}` {
		t.Fatalf("payload round trip mismatch: %q", got)
	}
}

func TestEnvelopeDigestCorruptionDetected(t *testing.T) {
	env, pub, _ := buildTestEnvelope(t)
	if err := VerifyEnvelope(env, Ed25519Verifier{Public: pub}); err != nil {
		t.Fatal(err)
	}
	// Rewrite the payload with one member's content flipped
	// (same length): the digest check must fail the whole
	// extraction (no partial restore).
	if err := tamperPayloadMember(t, env, "wifi/wifi-topology.json"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := RestoreEnvelope(env, RestoreOptions{}); err == nil || !strings.Contains(err.Error(), "digest mismatch") {
		t.Fatalf("corrupted payload must fail with digest mismatch, got %v", err)
	}
}

func TestEnvelopeManifestTamperDetected(t *testing.T) {
	env, pub, _ := buildTestEnvelope(t)
	// Tamper with the manifest JSON: signature verification must fail.
	for i := 0; i < len(env.ManifestJSON); i++ {
		env.ManifestJSON[i] ^= 0x01
		defer func(i int) { env.ManifestJSON[i] ^= 0x01 }(i)
		break
	}
	if err := VerifyEnvelope(env, Ed25519Verifier{Public: pub}); err == nil {
		t.Fatal("a tampered manifest must fail signature verification")
	}
}

func TestEnvelopeRejectsBadMagicAndOversize(t *testing.T) {
	if _, err := LoadEnvelope(strings.NewReader("NOTDUCK1xxxxxxxx"), 0); err == nil || !strings.Contains(err.Error(), "magic") {
		t.Fatalf("bad magic must be refused, got %v", err)
	}
	// A manifest chunk claiming 2 MiB exceeds the manifest cap.
	var buf bytes.Buffer
	buf.WriteString(MagicHeader)
	buf.Write([]byte{0x00, 0x20, 0x00, 0x00})
	if _, err := LoadEnvelope(bytes.NewReader(buf.Bytes()), 0); err == nil {
		t.Fatal("oversized manifest chunk must be refused")
	}
}

func TestEnvelopeDryRunReturnsNoBytes(t *testing.T) {
	env, _, _ := buildTestEnvelope(t)
	extracted, res, err := RestoreEnvelope(env, RestoreOptions{DryRun: true})
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if len(extracted) != 0 {
		t.Fatal("dry run must not return file bytes")
	}
	if res.Entries != 4 || len(res.Digests) != 4 {
		t.Fatalf("dry run must still verify and report digests: %+v", res)
	}
}

func TestBuilderRefusesMissingSourceAndDigestMismatch(t *testing.T) {
	entries, sources := sampleEntries()
	m, err := Build(entries, "h", "v", "r", "op", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	delete(sources, "wifi/wifi-topology.json")
	signer, _ := testSigner()
	var buf bytes.Buffer
	if err := BuildEnvelope(m, signer, sources, &buf); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing source must abort the build, got %v", err)
	}
	// Digest mismatch: the source data disagrees with the manifest.
	entries2, sources2 := sampleEntries()
	m2, _ := Build(entries2, "h", "v", "r", "op", time.Now())
	e := entries2[0]
	orig, err := io.ReadAll(mustSource(t, sources2, e.Path))
	if err != nil {
		t.Fatal(err)
	}
	if len(orig) == 0 {
		t.Fatal("sample source is empty")
	}
	tampered := append([]byte(nil), orig...)
	tampered[0] ^= 0xff
	sources2[e.Path] = Source{Entry: e, Data: func() (io.Reader, error) {
		return bytes.NewReader(tampered), nil
	}}
	if err := BuildEnvelope(m2, signer, sources2, &buf); err == nil || !strings.Contains(err.Error(), "disagree") {
		t.Fatalf("digest mismatch must abort the build, got %v", err)
	}
}

func TestInventoryCollectsAndExcludesSecrets(t *testing.T) {
	dir := t.TempDir()
	if err := writeTestFile(dir+"/state.json", `{"schemaVersion":1}`); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir+"/vault/records", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeTestFile(dir+"/vault/records/r1.json", `{"ciphertext":"x"}`); err != nil {
		t.Fatal(err)
	}
	// A symlink must be excluded, not followed.
	if err := symlinkTestFile(dir+"/link.json", dir+"/state.json"); err != nil {
		t.Fatal(err)
	}
	domains := []Domain{
		{Name: "network", Root: dir + "/state.json", Kind: KindNetwork, Required: true, Prefix: "network"},
		{Name: "vault", Root: dir + "/vault/records", Kind: KindVault, Required: true, Prefix: "vault/records"},
		{Name: "absent-optional", Root: dir + "/absent", Kind: KindState, Prefix: "absent"},
	}
	res, err := CollectInventory(domains, InventoryOptions{})
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if len(res.Entries) != 2 {
		t.Fatalf("expected 2 entries, got %+v", res.Entries)
	}
	paths := map[string]bool{}
	for _, e := range res.Entries {
		paths[e.Path] = true
		if e.Digest == "" || e.Mode != 0o600 {
			t.Fatalf("entry must carry digest and 0600 mode: %+v", e)
		}
	}
	if !paths["network/state.json"] || !paths["vault/records/r1.json"] {
		t.Fatalf("archive paths unexpected: %v", paths)
	}
	if len(res.Domains) != 2 {
		t.Fatalf("absent optional domain must be recorded, got %v", res.Domains)
	}
	// Required missing domain fails closed.
	domains[2].Required = true
	if _, err := CollectInventory(domains, InventoryOptions{}); err == nil {
		t.Fatal("a required absent domain must fail the export")
	}
	// The default inventory never carries the master key or rendered
	// plaintext; exclusions are reported for transparency.
	exc := SecretExclusions()
	reasons := ""
	for _, e := range exc {
		reasons += e.Path + " "
	}
	if !strings.Contains(reasons, "master.key") || !strings.Contains(reasons, "hostapd.conf") {
		t.Fatalf("secret exclusions incomplete: %s", reasons)
	}
}
