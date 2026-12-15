package qos

import (
	"context"
	"reflect"
	"testing"
	"time"
)

// Models the OwnedRunner contract when restoring a previous committed plan:
// it stages a new pending and leaves the committed journal unchanged.
type awaitingRollbackRunner struct {
	fakeRunner
	current, previous Plan
	pending           bool
}

func (r *awaitingRollbackRunner) Plans() (Plan, Plan)       { return r.current, r.previous }
func (r *awaitingRollbackRunner) PendingView() (Plan, bool) { return r.previous, r.pending }
func (r *awaitingRollbackRunner) Rollback(context.Context, Plan, Plan) (ApplyOutcome, error) {
	r.pending = true
	return ApplyOutcome{AwaitingConfirm: true, ConfirmDeadline: time.Now().Add(time.Minute)}, nil
}

func TestAuditRollbackAwaitingConfirmPreservesCommittedView(t *testing.T) {
	previous, current := samplePlan(t), samplePlan(t)
	previous.Steps[0].Comment = "previous"
	current.Steps[0].Comment = "current"
	runner := &awaitingRollbackRunner{previous: previous, current: current}
	controller, err := NewController(runner)
	if err != nil {
		t.Fatal(err)
	}
	out, err := controller.Rollback(context.Background())
	if err != nil || !out.AwaitingConfirm {
		t.Fatalf("rollback outcome=%+v err=%v", out, err)
	}
	durable, _ := runner.Plans()
	if !reflect.DeepEqual(controller.Current(), durable) {
		t.Fatalf("awaiting rollback changed committed view: controller=%q journal=%q", controller.Current().Steps[0].Comment, durable.Steps[0].Comment)
	}
}
