package api

import (
	"net/http"
	"strings"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/actions"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/breakglass"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/catalog"
)

func (h *Handler) handleActionCatalogDescribeRoute(w http.ResponseWriter, r *http.Request) {
	action := r.PathValue("action")
	h.handleActionCatalogDescribe(w, r, action)
}

func (h *Handler) handleActionCatalogDescribe(w http.ResponseWriter, _ *http.Request, actionName string) {
	action, ok := actions.Get(actionName)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "action not found")
		return
	}
	writeJSON(w, http.StatusOK, action.Metadata())
}

func (h *Handler) handleActionCatalogList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	scopeFilter := strings.TrimSpace(q.Get("scope"))
	typeFilter := strings.TrimSpace(q.Get("type"))
	if typeFilter == breakglass.TypeElevated {
		writeError(w, http.StatusBadRequest, "invalid_query", "elevated is not a trusted-action type")
		return
	}
	allActions := actions.List()
	metas := make([]interface{}, 0, len(allActions))
	for _, a := range allActions {
		meta := a.Metadata()
		if !catalog.MatchCredentialScope(meta.Scope, scopeFilter) {
			continue
		}
		if !catalog.MatchPrivilegeType(meta.Type, typeFilter) {
			continue
		}
		metas = append(metas, meta)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"items": metas, "count": len(metas)})
}
