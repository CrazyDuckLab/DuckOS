package ddns

import "testing"

func TestIndependentCGNATClassificationUsesFullPrefix(t *testing.T) {
	cases := []struct {
		ip   string
		want bool
	}{{"1.1.1.1", false}, {"8.8.8.8", false}, {"100.63.255.255", false}, {"100.64.0.0", true}, {"100.65.0.1", true}, {"100.100.0.1", true}, {"100.126.255.255", true}, {"100.127.255.255", true}, {"100.128.0.0", false}, {"2001:db8::1", false}}
	for _, c := range cases {
		t.Run(c.ip, func(t *testing.T) {
			defer func() {
				if p := recover(); p != nil {
					t.Errorf("valid IP %s caused a panic: %v", c.ip, p)
				}
			}()
			if got := IsWellKnownCGNAT(c.ip); got != c.want {
				t.Errorf("CGNAT(%s)=%v want %v", c.ip, got, c.want)
			}
		})
	}
}
