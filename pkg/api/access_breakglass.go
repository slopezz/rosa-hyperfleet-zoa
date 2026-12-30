package api

import (
	"net/http"
)

func (h *AccessHandler) handleAccessBreakglassApprove(w http.ResponseWriter, r *http.Request) {
	deployment, rawID := resolveCompoundResource(r.PathValue("id"))
	if rawID == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "id is required")
		return
	}
	if !h.accessDeploymentOK(deployment) {
		writeError(w, http.StatusBadRequest, "deployment_mismatch", "compound id deployment does not match this Access deployment")
		return
	}
	req, err := h.breakglassStore.Get(r.Context(), rawID)
	if err != nil {
		h.logger.Error("access approve get breakglass", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to load request")
		return
	}
	if req == nil {
		writeError(w, http.StatusNotFound, "not_found", "request not found")
		return
	}
	approver := accessOperator(r, h)
	if err := ApproveBreakglassRequest(r.Context(), h.approvalEngine, h.breakglassStore, req, approver); err != nil {
		h.logger.Error("access approve breakglass", "error", err)
		h.auditAccessBreakglassDecision(r, breakglassDecisionHTTPStatus(err), true, req)
		writeBreakglassDecisionError(w, err)
		return
	}
	updated, err := h.breakglassStore.Get(r.Context(), req.RequestID)
	if err != nil || updated == nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to load request after approve")
		return
	}
	writeJSON(w, http.StatusOK, updated)
	h.auditAccessBreakglassDecision(r, http.StatusOK, true, req)
}

func (h *AccessHandler) handleAccessBreakglassReject(w http.ResponseWriter, r *http.Request) {
	deployment, rawID := resolveCompoundResource(r.PathValue("id"))
	if rawID == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "id is required")
		return
	}
	if !h.accessDeploymentOK(deployment) {
		writeError(w, http.StatusBadRequest, "deployment_mismatch", "compound id deployment does not match this Access deployment")
		return
	}
	req, err := h.breakglassStore.Get(r.Context(), rawID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to load request")
		return
	}
	if req == nil {
		writeError(w, http.StatusNotFound, "not_found", "request not found")
		return
	}
	approver := accessOperator(r, h)
	if err := RejectBreakglassRequest(r.Context(), h.approvalEngine, h.breakglassStore, req, approver); err != nil {
		h.auditAccessBreakglassDecision(r, breakglassDecisionHTTPStatus(err), false, req)
		writeBreakglassDecisionError(w, err)
		return
	}
	updated, err := h.breakglassStore.Get(r.Context(), req.RequestID)
	if err != nil || updated == nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to load request after reject")
		return
	}
	writeJSON(w, http.StatusOK, updated)
	h.auditAccessBreakglassDecision(r, http.StatusOK, false, req)
}

func (h *AccessHandler) handleAccessExecutionApprove(w http.ResponseWriter, r *http.Request) {
	deployment, rawID := resolveCompoundResource(r.PathValue("id"))
	if rawID == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "id is required")
		return
	}
	if !h.accessDeploymentOK(deployment) {
		writeError(w, http.StatusBadRequest, "deployment_mismatch", "compound id deployment does not match this Access deployment")
		return
	}
	if h.executionStore == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "execution store not configured on Access")
		return
	}
	exec, err := h.executionStore.Get(r.Context(), rawID)
	if err != nil || exec == nil {
		writeError(w, http.StatusNotFound, "not_found", "execution not found")
		return
	}
	reviewer := accessOperator(r, h)
	if err := ApproveExecutionRequest(r.Context(), h.approvalEngine, h.executionStore, exec, reviewer); err != nil {
		h.auditAccessExecutionDecision(r, executionDecisionHTTPStatus(err), true, exec)
		writeExecutionDecisionError(w, err)
		return
	}
	updated, _ := h.executionStore.Get(r.Context(), rawID)
	writeJSON(w, http.StatusOK, updated)
	h.auditAccessExecutionDecision(r, http.StatusOK, true, exec)
}

func (h *AccessHandler) handleAccessExecutionReject(w http.ResponseWriter, r *http.Request) {
	deployment, rawID := resolveCompoundResource(r.PathValue("id"))
	if rawID == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "id is required")
		return
	}
	if !h.accessDeploymentOK(deployment) {
		writeError(w, http.StatusBadRequest, "deployment_mismatch", "compound id deployment does not match this Access deployment")
		return
	}
	if h.executionStore == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "execution store not configured on Access")
		return
	}
	exec, err := h.executionStore.Get(r.Context(), rawID)
	if err != nil || exec == nil {
		writeError(w, http.StatusNotFound, "not_found", "execution not found")
		return
	}
	reviewer := accessOperator(r, h)
	if err := RejectExecutionRequest(r.Context(), h.approvalEngine, h.executionStore, exec, reviewer); err != nil {
		h.auditAccessExecutionDecision(r, executionDecisionHTTPStatus(err), false, exec)
		writeExecutionDecisionError(w, err)
		return
	}
	updated, _ := h.executionStore.Get(r.Context(), rawID)
	writeJSON(w, http.StatusOK, updated)
	h.auditAccessExecutionDecision(r, http.StatusOK, false, exec)
}

func (h *AccessHandler) accessDeploymentOK(deployment string) bool {
	if deployment == "" || h.cfg == nil || h.cfg.DeploymentName == "" {
		return true
	}
	return deployment == h.cfg.DeploymentName
}

func accessOperator(r *http.Request, h *AccessHandler) string {
	signerARN := authenticatedCallerARN(r)
	if signerARN == "" {
		return ""
	}
	if result, err := ResolveIdentity(r.Context(), signerARN, "", h.sessionStore); err == nil && result.Operator != "" {
		return result.Operator
	}
	if username, _, err := ExtractSREIdentity(signerARN); err == nil {
		return username
	}
	return signerARN
}
