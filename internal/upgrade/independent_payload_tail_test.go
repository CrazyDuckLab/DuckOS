package upgrade

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"testing"
)

// The claimed complete archive contract must account for bytes after tar EOF,
// including a suffix contained inside the same gzip stream.
func TestIndependentPayloadRejectsNonzeroTarSuffix(t *testing.T) {
	var raw bytes.Buffer
	tw := tar.NewWriter(&raw)
	for _, name := range []string{"bin/duck-agent", "bin/duck-api", "BUILD-INFO.json"} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0644, Size: 1}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte("x"))
	}
	tw.Close()
	withSuffix := append(bytes.Clone(raw.Bytes()), []byte("unconsumed release content")...)
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	gz.Write(withSuffix)
	gz.Close()
	for _, c := range []struct {
		name    string
		payload []byte
	}{{"plain", withSuffix}, {"same-gzip-stream", compressed.Bytes()}} {
		t.Run(c.name, func(t *testing.T) {
			err := walkPayloadBounded(&Package{Payload: c.payload}, 8192, 64, func(string, []byte, os.FileMode) error { return nil })
			if err == nil {
				t.Fatal("nonzero bytes after tar EOF accepted despite complete-payload contract")
			}
		})
	}
}
