// speedlab/randomid.go: the shared opaque request-ID source. It is
// platform-neutral (crypto/rand only) so every caller on every host
// uses the same entropy source.
package speedlab

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
)

// SecureRandomID returns a 32-hex-character opaque identifier.
// Used by callers (CLI, API) to populate Request.ID before the
// Host sees the request. We expose this here so every caller
// uses the same entropy source.
func SecureRandomID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	return fmt.Sprintf("%032x", binary.BigEndian.Uint64(b[:8])) + fmt.Sprintf("%032x", binary.BigEndian.Uint64(b[8:]))
}
