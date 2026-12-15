package qos

import (
	"encoding/json"
	"testing"
)

// The kernel installs its own defaults on a device (noqueue on veth;
// mq + per-queue fq_codel on a multiqueue NIC). Those carry no
// operator intent, so baseline() admits them — the apply replaces them
// wholesale. Anything with a non-zero handle (operator state) stays
// refused. Live witness: the P067 generator's first live apply on eth2
// answered "external tc state is not owned by DuckOS" against the
// kernel's own mq/fq_codel defaults, which the kernel re-installs
// faster than any teardown.
func TestBaselineAdmitsKernelDefaults(t *testing.T) {
	kernelDefaults := []string{
		`{"qdisc":[{"kind":"noqueue","handle":"0:"}],"class":[],"filter":[]}`,
		`{"qdisc":[{"kind":"mq","handle":"0:"},{"kind":"fq_codel","handle":"0:"},{"kind":"fq_codel","handle":"0:"}],"class":[],"filter":[]}`,
		`{"qdisc":[{"kind":"pfifo_fast","handle":"0:"}],"class":[],"filter":[]}`,
		// The REAL multiqueue witness: mq classes ride along (one per
		// queue, "class":"mq") and stay kernel defaults.
		`{"qdisc":[{"kind":"mq","handle":"0:"},{"kind":"fq_codel","handle":"0:"}],"class":[{"class":"mq","handle":":1","root":true},{"class":"mq","handle":":2","root":true}],"filter":[]}`,
	}
	for _, raw := range kernelDefaults {
		if !baseline(json.RawMessage(raw)) {
			t.Fatalf("kernel default refused as baseline: %s", raw)
		}
	}
	operatorState := []string{
		// A custom handle is operator state — protected.
		`{"qdisc":[{"kind":"htb","handle":"1:"}],"class":[],"filter":[]}`,
		// A non-mq class is operator state even on handle 0:.
		`{"qdisc":[{"kind":"noqueue","handle":"0:"}],"class":[{"class":"htb","handle":"1:1"}],"filter":[]}`,
		// Any filter is operator state.
		`{"qdisc":[{"kind":"noqueue","handle":"0:"}],"class":[],"filter":[{"kind":"fw"}]}`,
	}
	for _, raw := range operatorState {
		if baseline(json.RawMessage(raw)) {
			t.Fatalf("operator state admitted as baseline: %s", raw)
		}
	}
}
