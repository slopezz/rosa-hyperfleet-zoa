package scheduler

// Break-glass worker hygiene (post-expiry GC). Sibling TA paths in gc.go: garbageCollect, orphanGC.

import (
	"context"
	"fmt"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/breakglass"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/labels"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/metrics"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
)

// garbageCollectBreakglass removes kube RBAC for expired grants and marks rows cleaned.
func (r *Reconciler) garbageCollectBreakglass(ctx context.Context) error {
	if r.executor == nil {
		return nil
	}
	items, err := r.breakglassStore.QueryByTargetAndStatus(ctx, r.cfg.TargetCluster, store.StatusExpired)
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.Cleaned {
			continue
		}
		if def, ok := breakglass.Get(item.Profile); ok && def.Metadata.Scope == breakglass.ScopeKube {
			r.executor.CleanupBreakglass(ctx, item.RequestID)
		}
		if err := r.breakglassStore.MarkCleaned(ctx, item.RequestID); err != nil {
			r.logger.Error("garbage collect failed", "pillar", PillarBreakglass, "phase", "garbage_collect", "request_id", item.RequestID, "error", err)
		}
	}
	return nil
}

const orphanGCBreakglassMinAge = 30 * time.Minute

// orphanGCBreakglass deletes zoa-bg kube objects when Dynamo has no row or the grant is no longer pending/active.
func (r *Reconciler) orphanGCBreakglass(ctx context.Context) error {
	if r.executor == nil {
		return nil
	}
	kube := r.executor.Kubernetes()
	if kube == nil {
		return nil
	}
	ns := labels.JobsNamespace()
	list, err := kube.CoreV1().ServiceAccounts(ns).List(ctx, metav1.ListOptions{
		LabelSelector: labels.BreakglassResourceSelector(),
	})
	if err != nil {
		return fmt.Errorf("listing break-glass service accounts: %w", err)
	}
	cutoff := time.Now().Add(-orphanGCBreakglassMinAge)
	var cleaned int
	for _, sa := range list.Items {
		if sa.CreationTimestamp.After(cutoff) {
			continue
		}
		requestID := strings.TrimSpace(sa.Labels[labels.KeyRequestID])
		if requestID == "" {
			requestID = breakglassRequestIDFromSAName(sa.Name)
		}
		if requestID == "" {
			continue
		}
		req, err := r.breakglassStore.Get(ctx, requestID)
		if err != nil {
			r.logger.Warn("orphan gc: dynamodb get failed", "pillar", PillarBreakglass, "request_id", requestID, "error", err)
			continue
		}
		if !shouldOrphanBreakglassKube(req, r.cfg.TargetCluster) {
			continue
		}
		r.logger.Warn("deleting orphan break-glass kube resources",
			"pillar", PillarBreakglass,
			"request_id", requestID,
			"service_account", sa.Name,
			"dynamo_missing", req == nil,
		)
		r.executor.CleanupBreakglass(ctx, requestID)
		if req != nil && req.Status == store.StatusExpired && !req.Cleaned {
			if err := r.breakglassStore.MarkCleaned(ctx, requestID); err != nil {
				r.logger.Error("garbage collect failed", "pillar", PillarBreakglass, "phase", "orphan_gc", "request_id", requestID, "error", err)
			}
		}
		metrics.EmitGCCleaned(r.cfg.TargetCluster, "breakglass")
		cleaned++
	}
	if cleaned > 0 {
		r.logger.Info("orphan gc completed", "pillar", PillarBreakglass, "cleaned", cleaned)
	}
	return nil
}

func breakglassRequestIDFromSAName(name string) string {
	const prefix = "zoa-bg-"
	if strings.HasPrefix(name, prefix) {
		return strings.TrimPrefix(name, prefix)
	}
	return ""
}

func shouldOrphanBreakglassKube(req *store.BreakglassRequest, targetCluster string) bool {
	if req == nil {
		return true
	}
	if req.TargetCluster != targetCluster {
		return false
	}
	switch req.Status {
	case store.StatusPending, store.StatusActive:
		return false
	default:
		return true
	}
}
