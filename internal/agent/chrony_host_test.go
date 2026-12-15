package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

// fakeChronyRunner scripts the exec calls and records writes.
type fakeChronyRunner struct {
	files  map[string]string
	ran    []string
	failOn map[string]bool
}

func (f *fakeChronyRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	f.ran = append(f.ran, key)
	if f.failOn[key] {
		return nil, os.ErrPermission
	}
	switch name {
	case "timedatectl":
		if len(args) > 0 && args[0] == "show" {
			return []byte("Timezone=Europe/Moscow\nNTP=yes\nNTPSynchronized=yes\n"), nil
		}
	case "date":
		return []byte("2026-10-30T12:00:00Z\n"), nil
	}
	return []byte{}, nil
}
func (f *fakeChronyRunner) WriteFile(path string, data []byte, perm os.FileMode) error {
	f.files[path] = string(data)
	return nil
}
func (f *fakeChronyRunner) ReadFile(path string) ([]byte, error) {
	if body, ok := f.files[path]; ok {
		return []byte(body), nil
	}
	return nil, os.ErrNotExist
}

func timeHostFixture() (*ChronyHost, *fakeChronyRunner) {
	runner := &fakeChronyRunner{files: map[string]string{
		"/etc/systemd/timesyncd.conf": "[Time]\nNTP=pool.debian.org\n",
	}}
	return &ChronyHost{runner: runner, ZoneinfoDir: "/usr/share/zoneinfo"}, runner
}

func TestTimeHostStatusAndValidation(t *testing.T) {
	h, _ := timeHostFixture()
	st := h.Status(context.Background())
	if st.Timezone != "Europe/Moscow" || !st.NTPActive || !st.Synchronized || !st.NTPOk {
		t.Fatalf("status %+v", st)
	}
	found := false
	for _, s := range st.Servers {
		if s == "pool.debian.org" {
			found = true
		}
	}
	if !found {
		t.Fatalf("servers %v", st.Servers)
	}

	if err := h.ValidateTimeConfig("No/SuchZone", false, nil); err == nil {
		t.Fatal("bogus timezone accepted")
	}
	if err := h.ValidateTimeConfig("UTC", true, []string{"bad name!"}); err == nil {
		t.Fatal("bogus server accepted")
	}
	if err := h.ValidateTimeConfig("UTC", true, nil); err == nil {
		t.Fatal("ntp without servers accepted")
	}
	if err := h.ValidateTimeConfig("UTC", false, nil); err != nil {
		t.Fatalf("ntp-off config refused: %v", err)
	}
}

func TestTimeHostApplyAndIPC(t *testing.T) {
	h, runner := timeHostFixture()
	access := identity.ForwardedAccess{Secret: strings.Repeat("s", 48)}
	h.Access = access
	handler := &Handler{}
	handler.EnableTime(h)
	token := identity.ForwardedToken(access.Secret, identity.User{Username: "owner", Role: identity.Owner})

	do := func(method, path, body string, withToken bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if withToken {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	res := do(http.MethodGet, TimePath, "", true)
	if res.Code != 200 {
		t.Fatalf("GET status %d", res.Code)
	}
	var st TimeStatus
	if err := json.Unmarshal(res.Body.Bytes(), &st); err != nil || st.Timezone != "Europe/Moscow" {
		t.Fatalf("status body %s", res.Body.String())
	}

	body := `{"timezone":"UTC","ntp":true,"servers":["pool.duckos.test","time.test"]}`
	res = do(http.MethodPut, TimePath+"/config", body, true)
	if res.Code != 200 {
		t.Fatalf("PUT status %d body %s", res.Code, res.Body.String())
	}
	dropin := runner.files[filepath.Join(TimesyncdDropInDir, TimesyncdDropInFile)]
	if !strings.Contains(dropin, "NTP=pool.duckos.test time.test") {
		t.Fatalf("dropin %q", dropin)
	}
	ran := strings.Join(runner.ran, "\n")
	if !strings.Contains(ran, "timedatectl set-timezone UTC") || !strings.Contains(ran, "timedatectl set-ntp yes") {
		t.Fatalf("ran %s", ran)
	}

	res = do(http.MethodPut, TimePath+"/config", `{"timezone":"No/SuchZone","ntp":false}`, true)
	if res.Code != 422 || !strings.Contains(res.Body.String(), "not present in the zone database") {
		t.Fatalf("refusal %d %s", res.Code, res.Body.String())
	}

	res = do(http.MethodPut, TimePath+"/config", body, false)
	if res.Code != 401 {
		t.Fatalf("no-token status %d", res.Code)
	}

	h2, _ := timeHostFixture()
	handler2 := &Handler{}
	handler2.EnableTime(h2)
	req := httptest.NewRequest(http.MethodPut, TimePath+"/config", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler2.ServeHTTP(rec, req)
	if rec.Code != 503 {
		t.Fatalf("no-access status %d", rec.Code)
	}
}
