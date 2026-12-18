package api

import (
	"net/http"
	"strings"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/breakglass"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/catalog"
)

func (h *Handler) handleBreakglassCatalogList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	scopeFilter := strings.TrimSpace(q.Get("scope"))
	typeFilter := strings.TrimSpace(q.Get("type"))
	items := breakglass.List()
	filtered := make([]breakglass.ProfileMetadata, 0, len(items))
	for _, m := range items {
		if !catalog.MatchCredentialScope(m.Scope, scopeFilter) {
			continue
		}
		if !catalog.MatchPrivilegeType(m.Type, typeFilter) {
			continue
		}
		filtered = append(filtered, m)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"items": filtered,
		"count": len(filtered),
	})
}

func (h *Handler) handleBreakglassCatalogDescribe(w http.ResponseWriter, r *http.Request) {
	profileName := r.PathValue("name")
	def, ok := breakglass.Get(profileName)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "unknown break-glass profile")
		return
	}
	targetType := h.cfg.TargetType
	if targetType == "" {
		targetType = breakglass.DefaultDescribeTargetType(def.Metadata)
	}
	writeJSON(w, http.StatusOK, breakglass.DescribeProfile(def, targetType))
}
