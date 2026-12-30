package breakglasscatalog

import (
	"fmt"
	"io"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/cli/parambind"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/actions"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/breakglass"
)

// FormatDescribeHumanLegacy is the pre-catalog-UX break-glass describe formatter (DUMP_UX before samples).
func FormatDescribeHumanLegacy(w io.Writer, p *client.ProfileMetadata) {
	if p == nil {
		return
	}
	fmt.Fprintf(w, "NAME:        %s\n", p.Name)
	fmt.Fprintf(w, "SCOPE:       %s\n", p.Scope)
	fmt.Fprintf(w, "TYPE:        %s\n", p.Type)
	if p.Authorization != nil {
		if raw, ok := p.Authorization["approval"]; ok && raw != nil {
			fmt.Fprintf(w, "APPROVAL:    %s\n", fmt.Sprint(raw))
		}
	}
	if ttl := requestTTLDescribe(p); ttl != "" {
		fmt.Fprintf(w, "Request TTL: %s (decision must complete before request expires)\n", ttl)
	}
	if ttl := grantTTLDescribe(p); ttl != "" {
		fmt.Fprintf(w, "Grant TTL:   %s after approve\n", ttl)
	}
	if p.Scope != "" {
		fmt.Fprintf(w, "Credential TTL: up to %s per activate (re-activate while grant valid)\n", breakglass.CredentialMaxTTLDisplay(p.Scope))
	}
	fmt.Fprintf(w, "DESCRIPTION: %s\n", p.Description)

	fmt.Fprintf(w, "\nREQUEST (global flags on every zoa breakglass request):\n")
	for _, m := range parambind.RequestModifiers() {
		req := ""
		if m.Required {
			req = " (required)"
		}
		fmt.Fprintf(w, "  %-28s %s%s\n", m.Flags, m.Description, req)
	}

	if len(p.Capabilities) > 0 {
		fmt.Fprintf(w, "\nCAPABILITIES:\n")
		for _, c := range p.Capabilities {
			fmt.Fprintf(w, "  • %s\n", c)
		}
	}
	if len(p.Restrictions) > 0 {
		fmt.Fprintf(w, "\nRESTRICTIONS:\n")
		for _, r := range p.Restrictions {
			fmt.Fprintf(w, "  ✗ %s\n", r)
		}
	}
	if p.Scope == breakglass.ScopeKube {
		target := p.TargetType
		if target == "" {
			target = actions.TargetTypeRC
		}
		def, ok := breakglass.Get(p.Name)
		if ok && def.RBAC != nil {
			rules := breakglass.EffectiveRBAC(def, target)
			fmt.Fprintf(w, "\nRBAC (target %s, %d rules):\n", target, len(rules))
			for i, rule := range rules {
				fmt.Fprintf(w, "  [%d] apiGroups=%v resources=%v verbs=%v\n", i+1, rule.APIGroups, rule.Resources, rule.Verbs)
			}
		}
	}
	if p.Scope == breakglass.ScopeAWS && len(p.IAMComposition) > 0 {
		fmt.Fprintf(w, "\nIAM:\n")
		for _, line := range p.IAMComposition {
			fmt.Fprintf(w, "  • %s\n", line)
		}
	}
	if len(p.Examples) > 0 {
		fmt.Fprintf(w, "\nEXAMPLES:\n")
		for _, ex := range p.Examples {
			fmt.Fprintf(w, "  %s\n", ex)
		}
	}
}

// ApprovalLegacyColumn is the old break-glass catalog APPROVAL cell (fmt.Sprint on raw approval JSON).
func ApprovalLegacyColumn(p client.ProfileMetadata) string {
	if p.Authorization == nil {
		return ""
	}
	raw, ok := p.Authorization["approval"]
	if !ok || raw == nil {
		return ""
	}
	if v, ok := raw.(string); ok {
		return v
	}
	return fmt.Sprint(raw)
}
