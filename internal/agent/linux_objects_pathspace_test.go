package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// The FRR observer's vtysh MUST carry the pathspace flag: on a
// managed install the DuckOS daemons run in the `duckos` pathspace,
// and a bare `vtysh -c show running-config` attaches to the default
// pathspace where nothing runs (live witness: outputs/codex-handoff
// -f94ed28 — the P034 page showed 0 rows while the running config HAD
// the committed route-map).
func TestPathspaceRunnerInjectsNFlag(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "vtysh")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + filepath.Join(dir, "argv.txt") + "\nexit 0\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))

	r := pathspaceObjectsRunner{pathspace: "duckos"}
	if _, err := r.Run(context.Background(), "vtysh", "-c", "show running-config"); err != nil {
		t.Fatalf("run: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "argv.txt"))
	if err != nil {
		t.Fatal(err)
	}
	argv := string(raw)
	if want := "-N\nduckos\n-c\nshow running-config\n"; argv != want {
		t.Fatalf("vtysh argv = %q, want %q", argv, want)
	}
}
