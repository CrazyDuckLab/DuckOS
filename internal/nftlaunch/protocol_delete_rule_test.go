// protocol_delete_rule_test.go: the owned-table handle-scoped delete
// the agent's underlay bookkeeping depends on (live witness: the
// grammar refused `delete rule`, so duplicate accepts accumulated).
package nftlaunch

import "testing"

func TestValidateTextBatchAllowsOwnedDeleteRule(t *testing.T) {
	batch := []byte("delete rule inet duckos input handle 19\n")
	if err := ValidateTextBatch(batch); err != nil {
		t.Fatalf("owned-table handle delete must be allowlisted: %v", err)
	}
	cases := map[string]string{
		"delete rule inet foreign input handle 19\n":        "foreign table",
		"delete rule inet duckos input handle abc\n":        "non-numeric handle",
		"delete rule inet duckos input handle 19 payload\n": "extra payload",
		"delete rule inet duckos ../evil handle 19\n":       "bad chain name",
		"delete rule inet duckos input\n":                   "missing handle tail",
	}
	for batch, why := range cases {
		if err := ValidateTextBatch([]byte(batch)); err == nil {
			t.Fatalf("%s must be refused (%s)", batch, why)
		}
	}
}
