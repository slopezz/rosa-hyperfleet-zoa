package api

import (
	"net/http"
)

func (h *AccessHandler) handleAccessExecutionList(w http.ResponseWriter, r *http.Request) {
	setAccessMetricsDeployment(w, h)
	if h.executionStore == nil {
		writeError(w, http.StatusServiceUnavailable, "not_configured", "execution store not configured on Access")
		return
	}

	q := r.URL.Query()
	opPtr, ok := applyAccessMineOperatorFilter(w, q, authenticatedCallerARN(r))
	if !ok {
		return
	}
	filter, limit := parseExecutionListFilter(q, opPtr)

	executions, err := h.executionStore.ListAll(r.Context(), limit, filter)
	if err != nil {
		h.logger.Error("access list executions", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to list executions")
		return
	}

	if listQueryFleetView(q) {
		h.recordAccessAudit(r, http.StatusOK, AuditActionRunsList, "", "", q.Get("target"),
			withAccessAuditPath(PathActionRuns))
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"items": executions,
		"count": len(executions),
	})
}

func (h *AccessHandler) handleAccessBreakglassList(w http.ResponseWriter, r *http.Request) {
	setAccessMetricsDeployment(w, h)
	q := r.URL.Query()
	opPtr, ok := applyAccessMineOperatorFilter(w, q, authenticatedCallerARN(r))
	if !ok {
		return
	}
	filter := parseBreakglassListFilter(q, opPtr)

	items, err := h.breakglassStore.ListAll(r.Context(), filter)
	if err != nil {
		h.logger.Error("access list breakglass requests", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to list requests")
		return
	}

	if listQueryFleetView(q) {
		h.recordAccessAudit(r, http.StatusOK, AuditActionBreakglassHistory, "", "", q.Get("target"),
			withAccessAuditPath(PathBreakglassRequests))
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"items": items,
		"count": len(items),
	})
}
