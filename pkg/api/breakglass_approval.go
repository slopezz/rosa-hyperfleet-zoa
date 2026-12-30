package api

import (
	"net/http"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
)

func (h *Handler) handleBreakglassRequestApprove(w http.ResponseWriter, r *http.Request) {
	_, id := resolveCompoundResource(r.PathValue("id"))
	req, err := h.breakglassStore.Get(r.Context(), id)
	if err != nil || req == nil {
		writeError(w, http.StatusNotFound, "not_found", "request not found")
		return
	}
	h.approveBreakglassByID(w, r, req)
}

func (h *Handler) handleBreakglassRequestReject(w http.ResponseWriter, r *http.Request) {
	_, id := resolveCompoundResource(r.PathValue("id"))
	req, err := h.breakglassStore.Get(r.Context(), id)
	if err != nil || req == nil {
		writeError(w, http.StatusNotFound, "not_found", "request not found")
		return
	}
	h.rejectBreakglassByID(w, r, req)
}

func (h *Handler) approveBreakglassByID(w http.ResponseWriter, r *http.Request, req *store.BreakglassRequest) {
	approver, _, _ := h.resolveIdentity(r)
	if err := ApproveBreakglassRequest(r.Context(), h.approvalEngine, h.breakglassStore, req, approver); err != nil {
		h.logger.Error("approve breakglass", "error", err)
		h.auditBreakglassDecision(r, breakglassDecisionHTTPStatus(err), true, req)
		writeBreakglassDecisionError(w, err)
		return
	}
	updated, err := h.breakglassStore.Get(r.Context(), req.RequestID)
	if err != nil || updated == nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to load request after approve")
		return
	}
	writeJSON(w, http.StatusOK, updated)
	h.auditBreakglassDecision(r, http.StatusOK, true, req)
}

func (h *Handler) rejectBreakglassByID(w http.ResponseWriter, r *http.Request, req *store.BreakglassRequest) {
	approver, _, _ := h.resolveIdentity(r)
	if err := RejectBreakglassRequest(r.Context(), h.approvalEngine, h.breakglassStore, req, approver); err != nil {
		h.auditBreakglassDecision(r, breakglassDecisionHTTPStatus(err), false, req)
		writeBreakglassDecisionError(w, err)
		return
	}
	updated, err := h.breakglassStore.Get(r.Context(), req.RequestID)
	if err != nil || updated == nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to load request after reject")
		return
	}
	writeJSON(w, http.StatusOK, updated)
	h.auditBreakglassDecision(r, http.StatusOK, false, req)
}
