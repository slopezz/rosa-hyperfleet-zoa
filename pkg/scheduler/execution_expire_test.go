package scheduler

import (
	"context"
	"testing"
	"time"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
)

func TestExpireApprovalExecutions_WhenRequestWindowPassed_ItShouldExpire(t *testing.T) {
	past := time.Now().Add(-time.Hour).Format(time.RFC3339Nano)
	mock := &mockExecutionStore{
		executions: []*store.Execution{
			{
				ID:               "exec-1",
				TargetCluster:    "test-cluster",
				Status:           store.StatusPending,
				Approval:         store.WorkflowApprovalPending,
				RequestExpiresAt: past,
			},
		},
	}
	r := NewReconciler(mock, nil, nil, nil, testConfig(), noopLogger())
	if err := r.expireApprovalExecutions(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(mock.transitions) != 1 || mock.transitions[0].To != store.StatusExpired {
		t.Fatalf("transitions = %+v, want one transition to expired", mock.transitions)
	}
}

func TestApprovalWindowCutoffExecution_WhenApprovalApproved_ItShouldUseDispatchExpiresAt(t *testing.T) {
	got := approvalWindowCutoffExecution(&store.Execution{
		Approval:          store.WorkflowApprovalApproved,
		DispatchExpiresAt: "dispatch-clock",
	})
	if got != "dispatch-clock" {
		t.Fatalf("got %q", got)
	}
}

func TestExpireApprovalExecutions_WhenDispatchWindowPassed_ItShouldExpire(t *testing.T) {
	past := time.Now().Add(-time.Hour).Format(time.RFC3339Nano)
	mock := &mockExecutionStore{
		executions: []*store.Execution{
			{
				ID:                "exec-2",
				TargetCluster:     "test-cluster",
				Status:            store.StatusPending,
				Approval:          store.WorkflowApprovalApproved,
				DispatchExpiresAt: past,
			},
		},
	}
	r := NewReconciler(mock, nil, nil, nil, testConfig(), noopLogger())
	if err := r.expireApprovalExecutions(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(mock.transitions) != 1 || mock.transitions[0].To != store.StatusExpired {
		t.Fatalf("transitions = %+v, want one transition to expired", mock.transitions)
	}
}
