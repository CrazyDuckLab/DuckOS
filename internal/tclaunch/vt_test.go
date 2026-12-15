package tclaunch

import "testing"

func TestValidateRollbackDel(t *testing.T) {
	for _, args := range [][]string{
		{"qdisc", "del", "dev", "eth2", "root", "handle", "1:"},
		{"qdisc", "del", "dev", "eth2", "root"},
	} {
		if _, err := ValidateRequest(Request{Op: OpMutate, Args: args}); err != nil {
			t.Errorf("args=%v refused: %v", args, err)
		}
	}
	if _, err := ValidateRequest(Request{Op: OpMutate, Args: []string{"qdisc", "del", "dev", "eth2", "root", "handle", "0:"}}); err != nil {
		t.Errorf("kernel-default 0: del refused: %v", err)
	}
}
