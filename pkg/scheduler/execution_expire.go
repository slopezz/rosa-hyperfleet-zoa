package scheduler

import (
	"context"
	"time"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/metrics"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
)

// Approval-window expiry for Trusted Actions (peer workflow; rows stay status=pending until dispatch).
// Sibling: breakglass_expire.go. Shared clock helpers: expire_clock.go.
//
// Reconciler pattern: GSI by target+status → per-row cutoff → transition to status=expired.
func (r *Reconciler) expireApprovalExecutions(ctx context.Context) error {
	items, err := r.executionStore.QueryByTargetAndStatus(ctx, r.cfg.TargetCluster, store.StatusPending)
	if err != nil {
		return err
	}
	now := time.Now()
	var expired int
	for _, exec := range items {
		did, err := r.expireApprovalExecutionIfNeeded(ctx, exec, now)
		if err != nil {
			r.logger.Error("approval window expire failed", "pillar", PillarTA, "phase", workerPhaseExpireApproval, "execution_id", exec.ID, "error", err)
			continue
		}
		if did {
			expired++
		}
	}
	if expired > 0 {
		r.logger.Info("approval window expired", "pillar", PillarTA, "count", expired)
	}
	return nil
}

// approvalWindowCutoffExecution picks request_expires_at vs dispatch_expires_at from approval state.
func approvalWindowCutoffExecution(exec *store.Execution) string {
	switch exec.Approval {
	case store.WorkflowApprovalPending:
		return exec.RequestExpiresAt
	case store.WorkflowApprovalApproved:
		return exec.DispatchExpiresAt
	default:
		return ""
	}
}

// expireApprovalExecutionIfNeeded transitions one row when its peer or dispatch clock has passed.
// Returns (true, nil) when status moved to expired.
func (r *Reconciler) expireApprovalExecutionIfNeeded(ctx context.Context, exec *store.Execution, now time.Time) (bool, error) {
	if exec.Approval != store.WorkflowApprovalPending && exec.Approval != store.WorkflowApprovalApproved {
		return false, nil
	}
	cutoff := approvalWindowCutoffExecution(exec)
	if !approvalWindowCutoffPassed(now, cutoff) {
		return false, nil
	}
	recordedAt := approvalWindowExpiredAt(now)
	if err := r.executionStore.TransitionWithMetadata(ctx, exec.ID, store.StatusPending, store.StatusExpired, map[string]interface{}{
		"completedAt": recordedAt,
	}); err != nil {
		return false, err
	}
	metrics.EmitExecution(r.cfg.TargetCluster, exec.Action, string(store.StatusExpired), exec.ExecutionMode, exec.Scope, exec.Type, 0)
	return true, nil
}
