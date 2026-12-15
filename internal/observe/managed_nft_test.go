package observe

import (
	"context"
	"errors"
	"testing"
)

func TestManagedNFTObservation(t *testing.T) {
	for _, tc := range []struct {
		name, data string
		err        error
		ok         bool
	}{
		{"observed", `{"nftables":[{"table":{}},{"chain":{}},{"rule":{}}]}`, nil, true},
		{"empty", `{"nftables":[]}`, nil, true},
		{"wrong-shape", `{"unrelated":[]}`, nil, false},
		{"launcher-error", `{"nftables":[]}`, errors.New("unavailable"), false},
		{"malformed", "{", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := Collector{ReadManagedNFT: func() ([]byte, error) { return []byte(tc.data), tc.err }}
			o := emptyOverview("test")
			c.observeNFT(context.Background(), &o)
			if (o.NFTables.Status == "available") != tc.ok || (len(o.Issues) == 0) != tc.ok {
				t.Fatalf("status=%v issues=%v", o.NFTables, o.Issues)
			}
			if tc.name == "observed" && (o.NFTables.Tables != 1 || o.NFTables.Chains != 1 || o.NFTables.Rules != 1) {
				t.Fatalf("wrong counts: %+v", o.NFTables)
			}
		})
	}
}
