package api

import (
	"errors"
	"net/http"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
)

func breakglassDecisionHTTPStatus(err error) int {
	switch {
	case errors.Is(err, approval.ErrNotPendingApproval):
		return http.StatusConflict
	case errors.Is(err, approval.ErrAlreadyReviewed):
		return http.StatusConflict
	case errors.Is(err, approval.ErrRequestExpired):
		return http.StatusGone
	case errors.Is(err, approval.ErrMissingReviewer):
		return http.StatusUnauthorized
	case errors.Is(err, approval.ErrSelfApprovalNotAllow):
		return http.StatusForbidden
	case errors.Is(err, approval.ErrPolicyDenied):
		return http.StatusForbidden
	default:
		return http.StatusInternalServerError
	}
}

func executionDecisionHTTPStatus(err error) int {
	return breakglassDecisionHTTPStatus(err)
}

func writeBreakglassDecisionError(w http.ResponseWriter, err error) {
	status := breakglassDecisionHTTPStatus(err)
	switch {
	case errors.Is(err, approval.ErrNotPendingApproval):
		writeError(w, status, "invalid_status", "request is not pending")
	case errors.Is(err, approval.ErrAlreadyReviewed):
		writeError(w, status, "already_reviewed", "request was already reviewed")
	case errors.Is(err, approval.ErrRequestExpired):
		writeError(w, status, "request_expired", "pending request expired")
	case errors.Is(err, approval.ErrMissingReviewer):
		writeError(w, status, "unauthorized", "could not resolve approver identity")
	case errors.Is(err, approval.ErrSelfApprovalNotAllow):
		writeError(w, status, "self_approval_not_allowed", "requester cannot approve own request")
	default:
		if pde, ok := approval.AsPolicyDenied(err); ok {
			writePolicyDenialError(w, status, pde)
			return
		}
		if errors.Is(err, approval.ErrPolicyDenied) {
			writeError(w, status, "policy_denied", "approver not permitted by policy")
			return
		}
		writeError(w, status, "internal_error", "failed to update break-glass request")
	}
}

func writeExecutionDecisionError(w http.ResponseWriter, err error) {
	status := executionDecisionHTTPStatus(err)
	switch {
	case errors.Is(err, approval.ErrNotPendingApproval):
		writeError(w, status, "invalid_status", "execution is not pending")
	case errors.Is(err, approval.ErrAlreadyReviewed):
		writeError(w, status, "already_reviewed", "execution was already reviewed")
	case errors.Is(err, approval.ErrRequestExpired):
		writeError(w, status, "request_expired", "pending execution expired")
	case errors.Is(err, approval.ErrMissingReviewer):
		writeError(w, status, "unauthorized", "could not resolve approver identity")
	case errors.Is(err, approval.ErrSelfApprovalNotAllow):
		writeError(w, status, "self_approval_not_allowed", "requester cannot approve own execution")
	default:
		if pde, ok := approval.AsPolicyDenied(err); ok {
			writePolicyDenialError(w, status, pde)
			return
		}
		if errors.Is(err, approval.ErrPolicyDenied) {
			writeError(w, status, "policy_denied", "approver not permitted by policy")
			return
		}
		writeError(w, status, "internal_error", "failed to update execution")
	}
}

func writePolicyDenialError(w http.ResponseWriter, status int, pde *approval.PolicyDeniedError) {
	d := pde.Primary()
	if d == nil {
		writeError(w, status, "policy_denied", "approver not permitted by policy")
		return
	}
	code := d.Code
	if code == "" {
		code = "policy_denied"
	}
	writeJSON(w, status, map[string]string{
		"kind":   "Error",
		"code":   code,
		"reason": d.Reason,
	})
}
