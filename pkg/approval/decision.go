package approval

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
)

var (
	ErrNotPendingApproval   = errors.New("approval: not pending")
	ErrAlreadyReviewed      = errors.New("approval: already reviewed")
	ErrRequestExpired       = errors.New("approval: request expired")
	ErrMissingReviewer      = errors.New("approval: missing reviewer")
	ErrSelfApprovalNotAllow = errors.New("approval: self approval not allowed")
	ErrPolicyDenied         = errors.New("approval: policy denied")
)

// IsSelfApproval reports whether err is ErrSelfApprovalNotAllow.
func IsSelfApproval(err error) bool {
	return errors.Is(err, ErrSelfApprovalNotAllow)
}

// Engine evaluates peer decisions and loads directory snapshots.
type Engine struct {
	Settings Settings
	S3       S3Getter
	Logger   *slog.Logger
	// Directory, when set, bypasses S3 (unit tests).
	Directory Directory
}

func (e *Engine) loadDirectory(ctx context.Context) (Directory, error) {
	if e.Directory != nil {
		return e.Directory, nil
	}
	if e.S3 == nil || e.Settings.DirectoryBucket == "" {
		return nil, fmt.Errorf("directory client not configured")
	}
	return LoadDirectoryFromS3(ctx, e.S3, e.Settings.DirectoryBucket, e.Settings.DirectoryKey)
}

func (e *Engine) checkPendingRow(approval string, requestExpiresAt string) error {
	if approval != WorkflowPending {
		if approval == WorkflowApproved || approval == WorkflowRejected {
			return ErrAlreadyReviewed
		}
		return ErrNotPendingApproval
	}
	if requestExpiresAt != "" {
		exp, err := time.Parse(time.RFC3339Nano, requestExpiresAt)
		if err == nil && time.Now().After(exp) {
			return ErrRequestExpired
		}
	}
	return nil
}

// ApproveBreakglass sets approval=approved; status stays pending until activate.
func (e *Engine) ApproveBreakglass(ctx context.Context, bg store.BreakglassStore, req *store.BreakglassRequest, reviewer string, peer PeerSpec, grantHours int) error {
	if req.Status != store.StatusPending {
		return ErrNotPendingApproval
	}
	if err := e.checkPendingRow(req.Approval, req.RequestExpiresAt); err != nil {
		return err
	}
	if err := e.authorizePeer(ctx, req.Operator, reviewer, peer); err != nil {
		return err
	}
	now := time.Now()
	grantExpires := now.Add(time.Duration(grantHours) * time.Hour)
	grantRFC := grantExpires.Format(time.RFC3339Nano)
	reviewedAt := now.Format(time.RFC3339Nano)
	updates := map[string]interface{}{
		"approval":        WorkflowApproved,
		"reviewer":        reviewer,
		"reviewedAt":      reviewedAt,
		"grantExpiresAt":  grantRFC,
		"targetStatusKey": store.BreakglassTargetStatusKey(store.StatusPending, grantRFC),
	}
	return bgStoreTransitionPending(ctx, bg, req.RequestID, updates)
}

// RejectBreakglass sets approval=rejected and status=rejected.
func (e *Engine) RejectBreakglass(ctx context.Context, bg store.BreakglassStore, req *store.BreakglassRequest, reviewer string, peer PeerSpec) error {
	if req.Status != store.StatusPending {
		return ErrNotPendingApproval
	}
	if err := e.checkPendingRow(req.Approval, req.RequestExpiresAt); err != nil {
		return err
	}
	if err := e.authorizePeer(ctx, req.Operator, reviewer, peer); err != nil {
		return err
	}
	now := time.Now()
	updates := map[string]interface{}{
		"approval":   WorkflowRejected,
		"reviewer":   reviewer,
		"reviewedAt": now.Format(time.RFC3339Nano),
	}
	return bg.Transition(ctx, req.RequestID, store.StatusPending, store.StatusRejected, updates)
}

func bgStoreTransitionPending(ctx context.Context, bg store.BreakglassStore, id string, updates map[string]interface{}) error {
	return bg.Transition(ctx, id, store.StatusPending, store.StatusPending, updates)
}

// ApproveExecution sets approval=approved; status stays pending until dispatch.
func (e *Engine) ApproveExecution(ctx context.Context, ex store.ExecutionStore, exec *store.Execution, reviewer string, peer PeerSpec, dispatchHours int) error {
	if exec.Status != store.StatusPending {
		return ErrNotPendingApproval
	}
	if err := e.checkPendingRow(exec.Approval, exec.RequestExpiresAt); err != nil {
		return err
	}
	if err := e.authorizePeer(ctx, exec.Operator, reviewer, peer); err != nil {
		return err
	}
	now := time.Now()
	dispatchExpires := now.Add(time.Duration(dispatchHours) * time.Hour)
	dispatchRFC := dispatchExpires.Format(time.RFC3339Nano)
	updates := map[string]interface{}{
		"approval":          WorkflowApproved,
		"reviewer":          reviewer,
		"reviewedAt":        now.Format(time.RFC3339Nano),
		"dispatchExpiresAt": dispatchRFC,
		"targetStatusKey":   store.ExecutionTargetStatusKey(store.StatusPending, dispatchRFC),
	}
	return ex.TransitionWithMetadata(ctx, exec.ID, store.StatusPending, store.StatusPending, updates)
}

// RejectExecution sets approval=rejected and status=rejected.
func (e *Engine) RejectExecution(ctx context.Context, ex store.ExecutionStore, exec *store.Execution, reviewer string, peer PeerSpec) error {
	if exec.Status != store.StatusPending {
		return ErrNotPendingApproval
	}
	if err := e.checkPendingRow(exec.Approval, exec.RequestExpiresAt); err != nil {
		return err
	}
	if err := e.authorizePeer(ctx, exec.Operator, reviewer, peer); err != nil {
		return err
	}
	now := time.Now()
	updates := map[string]interface{}{
		"approval":   WorkflowRejected,
		"reviewer":   reviewer,
		"reviewedAt": now.Format(time.RFC3339Nano),
	}
	return ex.TransitionWithMetadata(ctx, exec.ID, store.StatusPending, store.StatusRejected, updates)
}

func (e *Engine) authorizePeer(ctx context.Context, operator, reviewer string, peer PeerSpec) error {
	if reviewer == "" {
		return ErrMissingReviewer
	}
	dir, source, err := e.loadDirectoryForPeer(ctx)
	if err != nil {
		if e.Logger != nil {
			e.Logger.Error("approval directory load failed",
				"operator", operator,
				"reviewer", reviewer,
				"directory_source", source,
				"directory_bucket", e.Settings.DirectoryBucket,
				"directory_key", e.Settings.DirectoryKey,
				"error", err,
			)
		}
		return err
	}
	logDirectoryLoaded(e.Logger, source, e.Settings.DirectoryBucket, e.Settings.DirectoryKey, len(dir))
	return allowPeerApprove(e.Logger, operator, reviewer, peer, e.Settings, dir)
}

func (e *Engine) loadDirectoryForPeer(ctx context.Context) (Directory, string, error) {
	if e.Directory != nil {
		return e.Directory, "injected", nil
	}
	dir, err := e.loadDirectory(ctx)
	if err != nil {
		return nil, "s3", err
	}
	return dir, "s3", nil
}
