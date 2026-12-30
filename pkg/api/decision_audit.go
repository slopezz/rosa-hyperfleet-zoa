package api

import (
	"net/http"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
)

func (h *Handler) auditBreakglassDecision(r *http.Request, status int, approve bool, req *store.BreakglassRequest) {
	if req == nil {
		return
	}
	action := AuditActionBreakglassApprove
	suffix := "approve"
	if !approve {
		action = AuditActionBreakglassReject
		suffix = "reject"
	}
	h.recordAudit(r, status, action, req.RequestID,
		withReason(req.Reason), withAuditPath(breakglassAuditPath(req.Profile, suffix)))
}

func (h *Handler) auditExecutionDecision(r *http.Request, status int, approve bool, exec *store.Execution) {
	if exec == nil {
		return
	}
	auditAction, suffix := executionDecisionAuditMeta(approve)
	h.recordAudit(r, status, auditAction, exec.ID,
		withReason(exec.Reason), withAuditPath(trustedActionAuditPath(exec.Action, suffix)))
}

func (h *AccessHandler) auditAccessBreakglassDecision(r *http.Request, status int, approve bool, req *store.BreakglassRequest) {
	if req == nil {
		return
	}
	action := AuditActionBreakglassApprove
	suffix := "approve"
	if !approve {
		action = AuditActionBreakglassReject
		suffix = "reject"
	}
	h.recordAccessAudit(r, status, action, req.RequestID, req.Reason, req.TargetCluster,
		withAccessAuditPath(breakglassAuditPath(req.Profile, suffix)))
}

func (h *AccessHandler) auditAccessExecutionDecision(r *http.Request, status int, approve bool, exec *store.Execution) {
	if exec == nil {
		return
	}
	auditAction, suffix := executionDecisionAuditMeta(approve)
	h.recordAccessAudit(r, status, auditAction, exec.ID, exec.Reason, exec.TargetCluster,
		withAccessAuditPath(trustedActionAuditPath(exec.Action, suffix)))
}

func executionDecisionAuditMeta(approve bool) (auditAction, pathSuffix string) {
	if approve {
		return AuditActionExecutionApprove, "approve"
	}
	return AuditActionExecutionReject, "reject"
}
