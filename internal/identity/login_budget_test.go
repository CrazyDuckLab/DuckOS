// login_budget_test.go: the CA-002 login-budget contract — successful
// administrative logins never exhaust the failure budget that blocks
// operators, failed attempts are budgeted per trusted source (one
// hostile source cannot lock another out), a success clears the
// source's budget, the global CPU admission bound still exists, the
// failure map is bounded, and error identity never enumerates
// usernames.
package identity

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestLoginSuccessesDoNotConsumeFailureBudget(t *testing.T) {
	s, _ := freshService(t)
	defer s.Close()
	// Thirty successful administrative logins from one source: under
	// the old single counter the 11th locked every operator out.
	for i := 0; i < 30; i++ {
		if _, _, err := s.Login("owner", testPassword, "10.0.0.1"); err != nil {
			t.Fatalf("successful login %d must not be budget-blocked: %v", i+1, err)
		}
	}
}

func TestFailureBudgetIsPerSource(t *testing.T) {
	s, _ := freshService(t)
	defer s.Close()
	for i := 0; i < loginFailuresPerMinute; i++ {
		if _, _, err := s.Login("owner", "wrong-password", "10.0.0.1"); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("failure %d: %v", i+1, err)
		}
	}
	if _, _, err := s.Login("owner", "wrong-password", "10.0.0.1"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("the exhausted source must be rate-limited, got %v", err)
	}
	// A different source keeps its own budget.
	if _, _, err := s.Login("owner", testPassword, "10.0.0.2"); err != nil {
		t.Fatalf("an independent source must not be locked out: %v", err)
	}
}

func TestLoginSuccessClearsSourceBudget(t *testing.T) {
	s, _ := freshService(t)
	defer s.Close()
	for i := 0; i < loginFailuresPerMinute-1; i++ {
		_, _, _ = s.Login("owner", "wrong-password", "10.0.0.1")
	}
	if _, _, err := s.Login("owner", testPassword, "10.0.0.1"); err != nil {
		t.Fatalf("the successful login must pass: %v", err)
	}
	// The budget cleared: a fresh run of failures starts from zero and
	// exhausts again after the full budget.
	for i := 0; i < loginFailuresPerMinute; i++ {
		if _, _, err := s.Login("owner", "wrong-password", "10.0.0.1"); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("post-success failure %d must be an honest auth failure, got %v", i+1, err)
		}
	}
	if _, _, err := s.Login("owner", "wrong-password", "10.0.0.1"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("the re-armed budget must exhaust again, got %v", err)
	}
}

func TestGlobalCPUAdmissionStillBounded(t *testing.T) {
	s, _ := freshService(t)
	defer s.Close()
	// All attempts belong to the same minute even when the race detector
	// makes password verification slower than a real minute.
	now := s.window
	s.now = func() time.Time { return now }
	// freshService already spent one admission slot on its initial
	// login; the remaining budget is admission-1.
	for i := 0; i < loginAdmissionPerMinute-1; i++ {
		from := fmt.Sprintf("10.1.%d.%d:1", i/256, i%256)
		if _, _, err := s.Login("owner", testPassword, from); err != nil {
			t.Fatalf("admission login %d must pass: %v", i+1, err)
		}
	}
	now = s.window.Add(time.Minute - time.Nanosecond)
	if _, _, err := s.Login("owner", testPassword, "10.2.0.1"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("the global CPU admission bound must still exist, got %v", err)
	}
	now = now.Add(time.Nanosecond)
	if _, _, err := s.Login("owner", testPassword, "10.2.0.1"); err != nil {
		t.Fatalf("the next minute must reopen admission: %v", err)
	}
}

func TestFailureBudgetMapBounded(t *testing.T) {
	s, _ := freshService(t)
	defer s.Close()
	// The global login limit is much smaller than the map bound. Seed
	// recent failures so that a real failed login reaches the eviction
	// path regardless of how long password verification takes.
	now := s.window
	s.now = func() time.Time { return now }
	s.failures = make(map[string]*failureBudget, maxLoginTrackedSources)
	for i := 0; i < maxLoginTrackedSources; i++ {
		from := fmt.Sprintf("10.9.%d.%d:9", i/256, i%256)
		s.failures[from] = &failureBudget{window: now.Add(-time.Second), count: 1}
	}
	const oldest = "10.9.0.0:9"
	s.failures[oldest].window = now.Add(-30 * time.Second)
	const newest = "10.10.0.1:9"
	if _, _, err := s.Login("nobody", "wrong-password", newest); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("the new source must reach authentication: %v", err)
	}
	if len(s.failures) != maxLoginTrackedSources || s.failures[oldest] != nil ||
		s.failures[newest] == nil || s.failures[newest].count != 1 {
		t.Fatalf("expected the oldest entry to be replaced, size=%d", len(s.failures))
	}
	// The other entries expire one second before the newest one.
	s.evictFailureBudgets(now.Add(59 * time.Second))
	if len(s.failures) != 1 || s.failures[newest] == nil {
		t.Fatalf("expected only the newest budget to survive, size=%d", len(s.failures))
	}
}

func TestLoginErrorIdentityDoesNotEnumerateUsernames(t *testing.T) {
	s, _ := freshService(t)
	defer s.Close()
	_, _, unknownErr := s.Login("no-such-user", "whatever", "10.0.0.1")
	_, _, wrongPassErr := s.Login("owner", "wrong-password", "10.0.0.1")
	if !errors.Is(unknownErr, ErrUnauthorized) || !errors.Is(wrongPassErr, ErrUnauthorized) {
		t.Fatalf("both outcomes must be ErrUnauthorized: %v / %v", unknownErr, wrongPassErr)
	}
	if unknownErr != wrongPassErr {
		t.Fatal("unknown user and wrong password must be indistinguishable")
	}
}
