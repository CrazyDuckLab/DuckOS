// backup/builder.go: the streaming envelope builder. Consumes a
// validated manifest plus ordered data sources and produces the
// on-disk envelope:
//
//	DUCKBK01 | u32 len(manifestJSON) | manifestJSON
//	         | u32 len(signature)    | signature
//	         | gzip tar payload in manifest order
//
// Every entry's bytes are digested while they are written; a digest
// that disagrees with the manifest aborts the envelope before any
// consumer can mistake partial data for a complete backup. The
// builder never executes external commands and never reads a file
// itself: callers supply the bytes, which keeps secret-material
// policy (what may be exported at all) at the inventory layer.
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
)

// Source supplies the bytes of one manifest entry. Data must be
// exactly Entry.Size bytes; the builder fails closed otherwise.
type Source struct {
	Entry Entry
	// Data is the exact payload of the entry. Open errors abort
	// the build before the tar payload is committed.
	Data func() (io.Reader, error)
}

// Signer produces the detached signature over the canonical
// manifest bytes. The production implementation is the Ed25519
// upgrade signer; tests use StaticVerifier-style stubs.
type Signer func(manifestJSON []byte) ([]byte, error)

// BuildEnvelope streams the envelope for manifest and sources to w.
// Sources are consumed in manifest order; a missing or duplicate
// source is a hard error.
func BuildEnvelope(m Manifest, signer Signer, sources map[string]Source, w io.Writer) error {
	if err := m.Valid(); err != nil {
		return err
	}
	manifestJSON, err := EncodeManifest(m)
	if err != nil {
		return err
	}
	var signature []byte
	if signer != nil {
		if signature, err = signer(manifestJSON); err != nil {
			return fmt.Errorf("backup: signing failed: %w", err)
		}
		if len(signature) == 0 {
			return errors.New("backup: signer produced an empty signature")
		}
	} else {
		return errors.New("backup: a signer is required; unsigned backups are refused")
	}

	// The header chunks are written first, then the payload stream:
	// a reader that only parses the manifest can stop reading before
	// touching the (potentially large) payload.
	digests := make(map[string]string, len(m.Entries))
	orderedSources := make(map[string]Source, len(m.Entries))
	for _, e := range m.Entries {
		src, ok := sources[e.Path]
		if !ok {
			return fmt.Errorf("backup: source %q is missing from the supplied set", e.Path)
		}
		delete(sources, e.Path)
		orderedSources[e.Path] = src
	}
	if _, err := w.Write([]byte(MagicHeader)); err != nil {
		return err
	}
	if err := writeChunk(w, manifestJSON); err != nil {
		return err
	}
	if err := writeChunk(w, signature); err != nil {
		return err
	}

	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	for _, e := range m.Entries {
		src := orderedSources[e.Path]
		rd, err := src.Data()
		if err != nil {
			return fmt.Errorf("backup: source %q: %w", e.Path, err)
		}
		hdr := &tar.Header{
			Name:     e.Path,
			Size:     e.Size,
			Mode:     int64(e.Mode & 0o7777),
			ModTime:  timeOf(e.MTime),
			Typeflag: tar.TypeReg,
			Uname:    boundedOwner(e.Owner),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return fmt.Errorf("backup: tar header %q: %w", e.Path, err)
		}
		lr := &countingReader{r: rd}
		if _, err := io.Copy(tw, lr); err != nil {
			return fmt.Errorf("backup: tar payload %q: %w", e.Path, err)
		}
		if lr.n != e.Size {
			return fmt.Errorf("backup: source %q delivered %d bytes, manifest declares %d", e.Path, lr.n, e.Size)
		}
		sum := sha256.Sum256(lr.buf)
		d := hex.EncodeToString(sum[:])
		if e.Digest != "" && d != e.Digest {
			return fmt.Errorf("backup: source %q digest disagrees with the manifest", e.Path)
		}
		digests[e.Path] = d
	}
	if len(sources) != 0 {
		return fmt.Errorf("backup: %d supplied source(s) are not in the manifest", len(sources))
	}
	if err := tw.Close(); err != nil {
		return fmt.Errorf("backup: tar close: %w", err)
	}
	return gz.Close()
}

// writeChunk writes one length-prefixed chunk.
func writeChunk(w io.Writer, data []byte) error {
	var head [4]byte
	binary.BigEndian.PutUint32(head[:], uint32(len(data)))
	if _, err := w.Write(head[:]); err != nil {
		return err
	}
	_, err := w.Write(data)
	return err
}

// countingReader counts bytes and keeps a digestable copy only when
// the caller asks for one (the builder always digests).
type countingReader struct {
	r   io.Reader
	n   int64
	buf []byte
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.n += int64(n)
		c.buf = append(c.buf, p[:n]...)
	}
	return n, err
}

func boundedOwner(owner string) string {
	if len(owner) > 32 {
		return owner[:32]
	}
	return owner
}
