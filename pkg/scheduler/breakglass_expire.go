package scheduler

import (
	"context"
	"time"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/metrics"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
)

// Approval-window expiry for break-glass (peer + grant clocks).
// Sibling: execution_expire.go. Shared clock helpers: expire_clock.go.
//
// Reconciler pattern: GSI by target+status → per-row cutoff → transition to status=expired.
func (r *Reconciler) expireApprovalBreakglass(ctx context.Context) error {
	now := time.Now()
	var expired int
	for _, status := range []store.Status{store.StatusPending, store.StatusActive} {
		items, err := r.breakglassStore.QueryByTargetAndStatus(ctx, r.cfg.TargetCluster, status)
		if err != nil {
			return err
		}
		for _, item := range items {
			did, err := r.expireApprovalBreakglassIfNeeded(ctx, item, now)
			if err != nil {
				r.logger.Error("approval window expire failed", "pillar", PillarBreakglass, "phase", workerPhaseExpireApproval, "request_id", item.RequestID, "error", err)
				continue
			}
			if did {
				expired++
			}
		}
	}
	if expired > 0 {
		r.logger.Info("approval window expired", "pillar", PillarBreakglass, "count", expired)
	}
	return nil
}

// approvalWindowCutoffBreakglass picks request_expires_at vs grant_expires_at from status and approval.
func approvalWindowCutoffBreakglass(item *store.BreakglassRequest) string {
	switch item.Status {
	case store.StatusPending:
		if item.Approval == store.WorkflowApprovalApproved {
			return item.GrantExpiresAt
		}
		return item.RequestExpiresAt
	case store.StatusActive:
		return item.GrantExpiresAt
	default:
		return ""
	}
}

// expireApprovalBreakglassIfNeeded transitions one row when its approval/grant clock has passed.
// Returns (true, nil) when status moved to expired.
func (r *Reconciler) expireApprovalBreakglassIfNeeded(ctx context.Context, item *store.BreakglassRequest, now time.Time) (bool, error) {
	cutoff := approvalWindowCutoffBreakglass(item)
	if !approvalWindowCutoffPassed(now, cutoff) {
		return false, nil
	}
	from := item.Status
	expiredAt := approvalWindowExpiredAt(now)
	if err := r.breakglassStore.Transition(ctx, item.RequestID, from, store.StatusExpired, map[string]interface{}{
		"expiredAt": expiredAt,
	}); err != nil {
		return false, err
	}
	updated, err := r.breakglassStore.Get(ctx, item.RequestID)
	if err != nil || updated == nil {
		return true, nil
	}
	metrics.EmitGrantForBreakglassRequest(r.cfg.TargetCluster, "", updated)
	return true, nil
}
