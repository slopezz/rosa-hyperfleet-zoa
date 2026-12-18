package api

import (
	"net/http"
	"net/url"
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
