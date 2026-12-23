package upgrade

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func signedUpdate(t *testing.T, priv ed25519.PrivateKey, source, target string, payload []byte) Plan {
	t.Helper()
	m := buildManifest(t, payload)
	m.Architecture = runtime.GOARCH
	m.SourceVersion, m.TargetVersion = source, target
	manifest, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	body := append(ed25519.Sign(priv, manifest), manifest...)
	raw := append((Header{Magic: Magic, Format: FormatVer, BodyBytes: int64(len(body))}).Marshal(), body...)
	return Plan{Channel: ChannelStable, Release: Release{ID: target, Version: target, Arch: runtime.GOARCH, Channel: ChannelStable}, Payload: append(raw, payload...), Operator: "owner"}
}

func TestSupervisorStageChecksSignedSourceBeforePreparing(t *testing.T) {
	priv, pub := mustKey(t)
	for _, tt := range []struct {
		name, source, target, refusal string
	}{
		{"wrong source", "v1.0.2", "v1.0.4", "signed source version"},
		{"unknown active key", "v1.0.3", "v1.0.4", "active package verification failed"},
		{"missing active", "v1.0.3", "v1.0.4", "active package unavailable"},
		{"downgrade", "v1.0.3", "v1.0.2", "older than the running"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			store, err := NewReleaseStore(filepath.Join(dir, "store"), 1<<20)
			if err != nil {
				t.Fatal(err)
			}
			o := NewOrchestrator(store, []ed25519.PublicKey{pub}, runtime.GOARCH, nil)
			// The updater build, release ID and the Active manifest's own
			// source all differ from the signed Active target.
			o.runningVersion = "v1.0.2"
			o.state.Active = "slot-a"
			o.state.Candidate = "keep-this-candidate"
			s := &Supervisor{o: o, store: store, root: filepath.Join(dir, "installed")}
			if tt.name != "missing active" {
				signer := priv
				if tt.name == "unknown active key" {
					signer, _ = mustKey(t)
				}
				active := signedUpdate(t, signer, "v1.0.2", "v1.0.3", []byte("active"))
				if err := store.Materialize(ReleaseMeta{ID: o.state.Active}, active.Payload); err != nil {
					t.Fatal(err)
				}
			}
			before := s.State()
			plan := signedUpdate(t, priv, tt.source, tt.target, []byte("candidate"))
			if err := s.Stage(plan); err == nil || !strings.Contains(err.Error(), tt.refusal) {
				t.Fatalf("want refusal %q before native preparation, got %v", tt.refusal, err)
			}
			if !reflect.DeepEqual(before, s.State()) || s.Pending() {
				t.Fatal("refusal changed supervisor state")
			}
			for _, name := range []string{s.root, filepath.Join(store.dir, plan.Release.ID)} {
				if _, err := os.Lstat(name); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("refusal left or changed files at %s: %v", name, err)
				}
			}
		})
	}
}
