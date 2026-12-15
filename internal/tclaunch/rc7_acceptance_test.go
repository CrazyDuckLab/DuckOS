package tclaunch

import "testing"

func TestRC7TCRejectsUnownedAndExecutableMutations(t *testing.T) {
	// The plain del-root form is validator-admitted since the
	// kernel-default adoption (the launcher's server guard refuses it
	// unless the observed root IS a kernel default — the unprivileged
	// caller cannot reach tc without that admission).
	for _, args := range [][]string{
		{"qdisc", "replace", "dev", "mgmt0", "root", "netem", "loss", "100%"},
		{"filter", "add", "dev", "mgmt0", "ingress", "bpf", "obj", "/tmp/payload.o", "sec", "classifier"},
		{"qdisc", "replace", "dev", "wan0", "root", "handle", "100:", "netem", "loss", "100%"},
	} {
		if cmds, err := ValidateRequest(Request{Op: OpMutate, Args: args}); err == nil {
			t.Errorf("REPRODUCED: unrestricted privileged tc operation admitted: %v", cmds)
		}
	}
}

func TestRC7TCAdmitsProductionQdiscHandle(t *testing.T) {
	if _, err := ValidateRequest(Request{Op: OpMutate, Args: []string{"qdisc", "add", "dev", "wan0", "root", "handle", "1:", "fq_codel", "limit", "10000", "flows", "1024"}}); err != nil {
		t.Fatalf("REPRODUCED: production QoS handle rejected: %v", err)
	}
}
