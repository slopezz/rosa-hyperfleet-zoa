package api

import (
	"fmt"
	"net/http"
	"time"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/actions"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
)

func (h *Handler) handleExecutionApprove(w http.ResponseWriter, r *http.Request) {
	_, id := resolveCompoundResource(r.PathValue("id"))
	exec, err := h.executionStore.Get(r.Context(), id)
	if err != nil || exec == nil {
		writeError(w, http.StatusNotFound, "not_found", "execution not found")
		return
	}
	reviewer, _, _ := h.resolveIdentity(r)
	if err := ApproveExecutionRequest(r.Context(), h.approvalEngine, h.executionStore, exec, reviewer); err != nil {
		h.auditExecutionDecision(r, executionDecisionHTTPStatus(err), true, exec)
		writeExecutionDecisionError(w, err)
		return
	}
	updated, _ := h.executionStore.Get(r.Context(), id)
	writeJSON(w, http.StatusOK, updated)
	h.auditExecutionDecision(r, http.StatusOK, true, exec)
}

func (h *Handler) handleExecutionReject(w http.ResponseWriter, r *http.Request) {
	_, id := resolveCompoundResource(r.PathValue("id"))
	exec, err := h.executionStore.Get(r.Context(), id)
	if err != nil || exec == nil {
		writeError(w, http.StatusNotFound, "not_found", "execution not found")
		return
	}
	reviewer, _, _ := h.resolveIdentity(r)
	if err := RejectExecutionRequest(r.Context(), h.approvalEngine, h.executionStore, exec, reviewer); err != nil {
		h.auditExecutionDecision(r, executionDecisionHTTPStatus(err), false, exec)
		writeExecutionDecisionError(w, err)
		return
	}
	updated, _ := h.executionStore.Get(r.Context(), id)
	writeJSON(w, http.StatusOK, updated)
	h.auditExecutionDecision(r, http.StatusOK, false, exec)
}

func (h *Handler) handleExecutionDispatch(w http.ResponseWriter, r *http.Request) {
	h.dispatchExecution(w, r, r.PathValue("id"))
}

func (h *Handler) dispatchExecution(w http.ResponseWriter, r *http.Request, executionID string) {
	ctx := r.Context()
	exec, err := h.executionStore.Get(ctx, executionID)
	if err != nil || exec == nil {
		writeError(w, http.StatusNotFound, "not_found", "execution not found")
		return
	}
	operator, signerARN, sessionID := h.resolveIdentity(r)
	if exec.Operator != "" && operator != "" && exec.Operator != operator {
		writeError(w, http.StatusForbidden, "operator_mismatch", "only the requesting operator may dispatch")
		return
	}
	if exec.Status == store.StatusDispatched {
		writeError(w, http.StatusConflict, "already_dispatched", "execution was already dispatched")
		return
	}
	if exec.Status != store.StatusPending {
		writeError(w, http.StatusConflict, "invalid_status", "execution is not pending dispatch")
		return
	}
	switch exec.Approval {
	case approval.WorkflowNone, approval.WorkflowApproved:
	default:
		if exec.Approval == approval.WorkflowPending {
			writeError(w, http.StatusConflict, "approval_pending", "execution approval is still pending")
			return
		}
		if exec.Approval == approval.WorkflowRejected {
			writeError(w, http.StatusConflict, "approval_rejected", "execution was rejected")
			return
		}
		writeError(w, http.StatusConflict, "not_approved", "execution is not approved for dispatch")
		return
	}
	if exec.DispatchExpiresAt != "" {
		exp, err := time.Parse(time.RFC3339Nano, exec.DispatchExpiresAt)
		if err == nil && time.Now().After(exp) {
			writeError(w, http.StatusGone, "dispatch_expired", "dispatch window has expired")
			return
		}
	}

	action, ok := actions.Get(exec.Action)
	if !ok {
		writeError(w, http.StatusInternalServerError, "internal_error", "unknown action")
		return
	}
	now := time.Now().Format(time.RFC3339Nano)
	if err := h.executionStore.TransitionWithMetadata(ctx, executionID, store.StatusPending, store.StatusDispatched, map[string]interface{}{
		"dispatchedAt": now,
	}); err != nil {
		h.logger.Error("dispatch transition failed", "error", err, "execution_id", executionID)
		writeError(w, http.StatusConflict, "invalid_status", "could not dispatch execution")
		return
	}
	exec.Status = store.StatusDispatched
	exec.DispatchedAt = now

	h.recordAudit(r, http.StatusAccepted, exec.Action, executionID,
		withResolvedIdentity(operator, signerARN, sessionID), withReason(exec.Reason))

	if exec.ExecutionMode == "sync" {
		h.executeSyncAndRespond(w, ctx, exec, action, exec.Params, exec.Force)
		return
	}
	if err := h.executor.DispatchAsync(ctx, exec, action); err != nil {
		h.logger.Error("async dispatch failed", "error", err, "execution_id", executionID)
		_ = h.executionStore.TransitionWithMetadata(ctx, executionID, store.StatusDispatched, store.StatusFailed,
			map[string]interface{}{"completedAt": time.Now().Format(time.RFC3339Nano)})
		writeError(w, http.StatusInternalServerError, "dispatch_failed", "failed to dispatch async execution")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]interface{}{
		"id":             executionID,
		"status":         string(store.StatusDispatched),
		"dispatched_at":  now,
		"execution_mode": exec.ExecutionMode,
	})
}

func executionApprovalHint(deployment, executionID string) string {
	if deployment != "" {
		return fmt.Sprintf("zoa action approve %s/%s", deployment, executionID)
	}
	return fmt.Sprintf("zoa action approve %s", executionID)
}
