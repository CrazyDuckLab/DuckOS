package frr

import (
	"encoding/json"
	"os"
	"testing"
)

func TestRenderProbeFromFile(t *testing.T) {
	path := os.Getenv("RENDER_INPUT")
	if path == "" {
		t.Skip("no RENDER_INPUT")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	out, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(os.Getenv("RENDER_OUTPUT"), []byte(out), 0o644)
}
