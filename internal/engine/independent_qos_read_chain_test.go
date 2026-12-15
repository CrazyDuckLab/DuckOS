package engine

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/agent"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/qos"
)

type independentReadAccess struct{}

func (independentReadAccess) Authorize(token string, p identity.Permission) (identity.User, error) {
	if token == "synthetic-observer" && p == identity.Observe {
		return identity.User{Username: "observer", Role: identity.ReadOnly}, nil
	}
	return identity.User{}, errors.New("not authorized")
}

type independentQoSHost struct{}

func (independentQoSHost) QoS(context.Context) (qos.Status, error) { return qos.Status{}, nil }
func (independentQoSHost) Apply(context.Context, qos.Plan) (qos.ApplyOutcome, error) {
	panic("read-only test")
}
func (independentQoSHost) Rollback(context.Context) (qos.ApplyOutcome, error) {
	panic("read-only test")
}
func (independentQoSHost) Confirm(context.Context) (qos.ApplyOutcome, error) {
	panic("read-only test")
}
func (independentQoSHost) PreviewState(context.Context) (qos.RunnerState, error) {
	return qos.RunnerState{}, nil
}

// An ordinary observer read, using production Engine and Agent dispatch.
// No kernel operation or authorization bypass is exercised.
func TestIndependentQoSReadChainRemainsAvailable(t *testing.T) {
	h := agent.NewHandler(nil)
	h.EnableQoS(independentQoSHost{})
	h.EnableQoSAccess(independentReadAccess{})
	control := httptest.NewRecorder()
	req := httptest.NewRequest("GET", agent.QoSPath, nil)
	req.Header.Set("Authorization", "Bearer synthetic-observer")
	h.ServeHTTP(control, req)
	if control.Code != 200 {
		t.Fatalf("authorized control read: %d %s", control.Code, control.Body.String())
	}
	e := New("/unused.sock", "test")
	e.client = &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		t.Logf("Engine request Authorization=%q; Agent status=%d", r.Header.Get("Authorization"), rec.Code)
		return rec.Result(), nil
	})}
	if _, err := e.QoS(context.Background(), "synthetic-observer"); err != nil {
		t.Fatalf("public QoS read chain is broken: %v", err)
	}
}
