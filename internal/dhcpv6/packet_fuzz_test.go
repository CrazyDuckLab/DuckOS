package dhcpv6

import (
	"testing"
	"time"
)

// FuzzParse exercises the DHCPv6 wire parser with malformed and
// adversarial datagrams: truncated headers, bogus option lengths,
// overlapping options, invalid DUIDs, huge counts. The parser must
// never panic and must never loop; every malformed input returns an
// error or a bounded message.
func FuzzParse(f *testing.F) {
	// Seeds: minimal Solicit, truncated, bogus option length, a valid
	// Reply with IAPD (from the packet tests), and random noise.
	seeds := [][]byte{
		{1, 0, 0, 1},                    // Solicit header
		{1},                             // truncated
		{2, 0, 0, 1, 0, 8, 0, 99, 1, 2}, // bogus option length
		{7, 0, 0, 1, 0, 0, 0, 0},        // Reply, no options
		{7, 0, 0, 1, 0, 44, 0, 40, 0, 25, 0, 0, 0, 1, // IAPD option
			0, 0, 0, 0, 0, 24, 0, 26, 0, 0, 0, 0, 48, 64,
			0x20, 0x01, 0x0d, 0xb8, 0xf0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = Parse(data)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatalf("Parse blocked for 2s on input %x", data)
		}
	})
}
