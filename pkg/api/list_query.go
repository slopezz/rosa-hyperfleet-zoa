package api

import (
	"fmt"
	"net/http"
	"net/url"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
)

// listQueryMine is true for operator-scoped list APIs (zoa session/breakglass/action list).
func listQueryMine(q url.Values) bool {
	return q.Get("mine") == "true"
}

// listQueryFleetView is true for fleet/history lists (may audit cross-operator reads).
func listQueryFleetView(q url.Values) bool {
	return !listQueryMine(q)
}

// applyAPIMineOperatorFilter resolves the operator filter for API-plane lists (Handler).
// Fleet view: optional ?operator=; mine=true: caller identity only.
func applyAPIMineOperatorFilter(w http.ResponseWriter, q url.Values, resolvedOperator string) (operator *string, ok bool) {
	if listQueryFleetView(q) {
		if v := q.Get("operator"); v != "" {
			return &v, true
		}
		return nil, true
	}
	if resolvedOperator == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "could not resolve operator identity")
		return nil, false
	}
	if q.Get("operator") != "" {
		writeError(w, http.StatusBadRequest, "invalid_query", "operator filter is not allowed with mine=true")
		return nil, false
	}
	return &resolvedOperator, true
}

// applyAccessMineOperatorFilter resolves operator for Access session list (SigV4 laptop identity).
func applyAccessMineOperatorFilter(w http.ResponseWriter, q url.Values, operatorARN string) (operator *string, ok bool) {
	if listQueryFleetView(q) {
		if v := q.Get("operator"); v != "" {
			return &v, true
		}
		return nil, true
	}
	if q.Get("operator") != "" {
		writeError(w, http.StatusBadRequest, "invalid_query", "operator filter is not allowed with mine=true")
		return nil, false
	}
	username, _, err := ExtractSREIdentity(operatorARN)
	if err != nil || username == "" {
		writeError(w, http.StatusBadRequest, "invalid_identity", "cannot extract SRE identity")
		return nil, false
	}
	return &username, true
}

// parseListLimit reads ?limit= with default and 200 cap (action/breakglass list APIs).
func parseListLimit(q url.Values, defaultLimit int) int {
	limit := defaultLimit
	if v := q.Get("limit"); v != "" {
		if n, err := fmt.Sscanf(v, "%d", &limit); n == 1 && err == nil {
			if limit > 200 {
				limit = 200
			}
		}
	}
	return limit
}

// parseExecutionListFilter builds store filters from query string (API and Access planes).
func parseExecutionListFilter(q url.Values, operator *string) (*store.ListFilter, int) {
	filter := &store.ListFilter{Operator: operator}
	if v := q.Get("target"); v != "" {
		filter.Target = &v
	}
	if v := q.Get("status"); v != "" {
		s := store.Status(v)
		filter.Status = &s
	}
	if v := q.Get("execution_mode"); v != "" {
		filter.ExecutionMode = &v
	}
	if v := q.Get("action"); v != "" {
		filter.Action = &v
	}
	if v := q.Get("type"); v != "" {
		filter.Type = &v
	}
	if v := q.Get("scope"); v != "" {
		filter.Scope = &v
	}
	if q.Get("dry_run") == "true" {
		dryRun := true
		filter.DryRun = &dryRun
	}
	if q.Get("force") == "true" {
		force := true
		filter.Force = &force
	}
	if v := q.Get("since"); v != "" {
		if t, err := parseTimeValue(v); err == nil {
			filter.Since = &t
		}
	}
	if v := q.Get("until"); v != "" {
		if t, err := parseUntilTimeValue(v); err == nil {
			filter.Before = &t
		}
	}
	if v := q.Get("approval"); v != "" {
		filter.Approval = &v
	}
	if v := q.Get("reviewer"); v != "" {
		filter.Reviewer = &v
	}
	return filter, parseListLimit(q, 50)
}

// parseBreakglassListFilter builds break-glass list filters from query (API and Access).
func parseBreakglassListFilter(q url.Values, operator *string) *store.BreakglassFilter {
	filter := &store.BreakglassFilter{
		Limit:    parseListLimit(q, 50),
		Operator: operator,
	}
	if v := q.Get("target"); v != "" {
		filter.Target = &v
	}
	if v := q.Get("profile"); v != "" {
		filter.Profile = &v
	}
	if v := q.Get("status"); v != "" {
		s := store.Status(v)
		filter.Status = &s
	}
	if v := q.Get("approval"); v != "" {
		filter.Approval = &v
	}
	if v := q.Get("reviewer"); v != "" {
		filter.Reviewer = &v
	}
	if v := q.Get("since"); v != "" {
		if t, err := parseTimeValue(v); err == nil {
			filter.Since = &t
		}
	}
	if v := q.Get("reviewed_since"); v != "" {
		if t, err := parseTimeValue(v); err == nil {
			filter.ReviewedSince = &t
		}
	}
	if v := q.Get("until"); v != "" {
		if t, err := parseUntilTimeValue(v); err == nil {
			filter.Before = &t
		}
	}
	return filter
}
