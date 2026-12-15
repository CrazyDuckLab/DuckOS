// backup/inspector.go: read-only loading of an on-disk envelope.
// The inspector enforces the size bounds before any large allocation
// and never trusts the manifest: every field is re-validated and the
// caller can verify the signature and digests through the existing
// Verifier surface.
package backup

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"
)

// MaxEnvelopeWireBytes bounds one envelope read into memory. The
// compressed payload is never larger than this; the uncompressed
// expansion is bounded by MaxTotalBytes during extraction.
const MaxEnvelopeWireBytes = 2 << 30 // 2 GiB compressed

// LoadEnvelope reads and validates the envelope framing: magic,
// bounded manifest chunk, bounded signature chunk, payload. It does
// not decompress the payload; extraction walks it separately.
func LoadEnvelope(r io.Reader, maxBytes int64) (*Envelope, error) {
	if maxBytes <= 0 || maxBytes > MaxEnvelopeWireBytes {
		maxBytes = MaxEnvelopeWireBytes
	}
	lr := &io.LimitedReader{R: r, N: maxBytes}
	magic := make([]byte, len(MagicHeader))
	if _, err := io.ReadFull(lr, magic); err != nil {
		return nil, fmt.Errorf("backup: envelope magic: %w", err)
	}
	if string(magic) != MagicHeader {
		return nil, errors.New("backup: envelope magic mismatch")
	}
	manifestJSON, err := readChunk(lr)
	if err != nil {
		return nil, fmt.Errorf("backup: manifest chunk: %w", err)
	}
	if len(manifestJSON) > MaxManifestBytes {
		return nil, errors.New("backup: manifest exceeds the manifest cap")
	}
	signature, err := readChunk(lr)
	if err != nil {
		return nil, fmt.Errorf("backup: signature chunk: %w", err)
	}
	if len(signature) > 4096 {
		return nil, errors.New("backup: signature exceeds the signature cap")
	}
	manifest, err := DecodeManifest(manifestJSON)
	if err != nil {
		return nil, fmt.Errorf("backup: manifest decode: %w", err)
	}
	payload, err := io.ReadAll(io.LimitReader(lr, lr.N))
	if err != nil {
		return nil, fmt.Errorf("backup: payload read: %w", err)
	}
	if int64(len(payload)) >= maxBytes {
		return nil, errors.New("backup: envelope exceeds the read bound")
	}
	return &Envelope{
		Header:       magic,
		Signature:    signature,
		ManifestJSON: manifestJSON,
		Payload:      payload,
		Manifest:     manifest,
		PayloadSize:  int64(len(payload)),
	}, nil
}

func readChunk(r io.Reader) ([]byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(head[:])
	if n == 0 || n > MaxManifestBytes {
		return nil, errors.New("backup: chunk length out of bounds")
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, err
	}
	return data, nil
}

// ExtractEntry is one restored file: path, mode, bytes. The restorer
// hands these to the caller instead of touching the filesystem
// itself, so secret-material and ownership policy stay with the
// privileged host layer.
type ExtractedEntry struct {
	Path string
	Mode uint32
	Data []byte
}

// RestoreOptions bound and shape an extraction.
type RestoreOptions struct {
	// MaxBytes caps the uncompressed total; a payload that would
	// expand beyond it is refused (zip-bomb guard).
	MaxBytes int64
	// DryRun verifies every digest without returning file bytes.
	DryRun bool
}

// RestoreResult summarises one extraction pass.
type RestoreResult struct {
	Entries    int
	TotalBytes int64
	// Digests maps path → sha256 hex for post-restore admission
	// checks; empty in dry-run mode only when the envelope is empty.
	Digests map[string]string
}

// RestoreEnvelope walks the gzipped tar payload in manifest order,
// verifying each member's digest against the manifest before its
// bytes are handed to the caller. Any digest mismatch, unknown
// member, truncated payload or bound violation fails the whole
// extraction: a partial restore is never produced.
func RestoreEnvelope(env *Envelope, opts RestoreOptions) ([]ExtractedEntry, RestoreResult, error) {
	if opts.MaxBytes <= 0 || opts.MaxBytes > MaxTotalBytes {
		opts.MaxBytes = MaxTotalBytes
	}
	if err := env.Manifest.Valid(); err != nil {
		return nil, RestoreResult{}, fmt.Errorf("backup: manifest invalid: %w", err)
	}
	gz, err := gzip.NewReader(newByteReader(env.Payload))
	if err != nil {
		return nil, RestoreResult{}, fmt.Errorf("backup: payload is not gzip: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	out := make([]ExtractedEntry, 0, len(env.Manifest.Entries))
	digests := map[string]string{}
	var total int64
	for _, e := range env.Manifest.Entries {
		hdr, err := tr.Next()
		if err != nil {
			return nil, RestoreResult{}, fmt.Errorf("backup: payload member %q: %w", e.Path, err)
		}
		if hdr.Name != e.Path {
			return nil, RestoreResult{}, fmt.Errorf("backup: payload order mismatch: expected %q, found %q", e.Path, hdr.Name)
		}
		if hdr.Typeflag != tar.TypeReg {
			return nil, RestoreResult{}, fmt.Errorf("backup: payload member %q is not a regular file", e.Path)
		}
		if hdr.Size != e.Size {
			return nil, RestoreResult{}, fmt.Errorf("backup: payload member %q size %d disagrees with the manifest %d", e.Path, hdr.Size, e.Size)
		}
		total += e.Size
		if total > opts.MaxBytes {
			return nil, RestoreResult{}, fmt.Errorf("backup: extraction exceeds the %d byte bound", opts.MaxBytes)
		}
		data := make([]byte, e.Size)
		if _, err := io.ReadFull(tr, data); err != nil {
			return nil, RestoreResult{}, fmt.Errorf("backup: payload member %q truncated: %w", e.Path, err)
		}
		sum := sha256.Sum256(data)
		d := hex.EncodeToString(sum[:])
		if e.Digest != "" && d != e.Digest {
			return nil, RestoreResult{}, fmt.Errorf("backup: payload member %q digest mismatch", e.Path)
		}
		digests[e.Path] = d
		if !opts.DryRun {
			out = append(out, ExtractedEntry{Path: e.Path, Mode: e.Mode, Data: data})
		}
	}
	// The payload must end exactly after the last manifest member.
	if _, err := tr.Next(); err != io.EOF {
		return nil, RestoreResult{}, errors.New("backup: payload carries members outside the manifest")
	}
	return out, RestoreResult{Entries: len(env.Manifest.Entries), TotalBytes: total, Digests: digests}, nil
}

func newByteReader(b []byte) io.Reader { return newSliceReader(b) }

func timeOf(unix int64) time.Time {
	if unix <= 0 {
		return time.Unix(0, 0).UTC()
	}
	return time.Unix(unix, 0).UTC()
}
