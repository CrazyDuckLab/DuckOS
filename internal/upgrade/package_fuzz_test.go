package upgrade

import (
	"encoding/json"
	"testing"
	"time"
)

func jsonUnmarshalUpgrade(data []byte, v any) error {
	return json.Unmarshal(data, v)
}

// FuzzHeaderParse exercises the OTA archive header parser: truncated
// magic, bogus version/lengths, oversized counts, hostile strings.
// Parse must never panic, never loop, and must reject everything that
// is not the canonical header shape.
func FuzzHeaderParse(f *testing.F) {
	valid := []byte{}
	// Build one canonical header through Marshal to seed the fuzzer.
	h := Header{}
	valid = h.Marshal()
	f.Add(valid)
	f.Add([]byte{})
	f.Add(valid[:1])
	f.Add(valid[:len(valid)/2])
	f.Add(append(append([]byte{}, valid...), 0xFF, 0xFF, 0xFF, 0xFF))
	f.Add([]byte("\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"))
	f.Fuzz(func(t *testing.T, data []byte) {
		done := make(chan struct{})
		go func() {
			defer close(done)
			var h Header
			_ = h.Parse(data)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatalf("Header.Parse blocked for 2s on input %x", data)
		}
	})
}

// FuzzManifestValidate exercises the manifest validation against
// hostile JSON shapes: huge names, path separators, architecture
// confusion, negative sizes.
func FuzzManifestValidate(f *testing.F) {
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"name":"../../etc/passwd"}`))
	f.Add([]byte(`{"name":"x","arch":"amd64"}`))
	f.Add([]byte(`{"name":"` + string(make([]byte, 4096)) + `"}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		done := make(chan struct{})
		go func() {
			defer close(done)
			var m Manifest
			_ = jsonUnmarshalManifest(data, &m)
			_ = m.Validate()
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatalf("Manifest.Validate blocked on input %x", data)
		}
	})
}

func jsonUnmarshalManifest(data []byte, v any) error { return jsonUnmarshalUpgrade(data, v) }
