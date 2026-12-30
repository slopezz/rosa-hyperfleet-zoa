package catalogauth

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/breakglass"
)

const authDescribeIndent = "  "
const authChecksIndent = "    "

// ApprovalMode returns none or peer for catalog tables and describe headers.
func ApprovalMode(raw json.RawMessage) string {
	ca, err := approval.ParseCatalogApproval(raw)
	if err != nil || !ca.RequiresPeer {
		return approval.WorkflowNone
	}
	return "peer"
}

// ApprovalRawFromProfile reads authorization.approval from API-shaped profile metadata.
func ApprovalRawFromProfile(p client.ProfileMetadata) json.RawMessage {
	return rawMessageFromAuthMap(p.Authorization, "approval")
}

func rawMessageFromAuthMap(auth map[string]interface{}, key string) json.RawMessage {
	if auth == nil {
		return nil
	}
	raw, ok := auth[key]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case json.RawMessage:
		return v
	case []byte:
		return json.RawMessage(v)
	case string:
		return json.RawMessage(v)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return nil
		}
		return b
	}
}

// RequestTTL formats request_hours for TA or BG catalog/describe.
func RequestTTL(hours int) string {
	if hours <= 0 {
		return ""
	}
	return fmt.Sprintf("%dh", hours)
}

// DispatchTTL formats dispatch_hours (TA).
func DispatchTTL(hours int) string {
	if hours <= 0 {
		return ""
	}
	return fmt.Sprintf("%dh", hours)
}

// GrantTTL formats grant_hours (break-glass).
func GrantTTL(hours int) string {
	if hours <= 0 {
		return ""
	}
	return fmt.Sprintf("%dh", hours)
}

// WriteTAAuthorizationHuman prints the catalog authorization block for TA describe.
func WriteTAAuthorizationHuman(w io.Writer, auth client.ActionAuthorization) {
	mode := ApprovalMode(auth.Approval)
	fmt.Fprintln(w, "AUTHORIZATION:")
	fmt.Fprintf(w, "%sAPPROVAL:     %s\n", authDescribeIndent, mode)
	if mode == approval.WorkflowNone {
		return
	}
	if s := RequestTTL(auth.RequestHours); s != "" {
		fmt.Fprintf(w, "%sREQUEST TTL:  %s\n", authDescribeIndent, s)
	}
	if s := DispatchTTL(auth.DispatchHours); s != "" {
		fmt.Fprintf(w, "%sDISPATCH TTL: %s\n", authDescribeIndent, s)
	}
	writeChecksHuman(w, auth.Approval)
}

// WriteBGAuthorizationHuman prints the catalog authorization block for break-glass describe.
func WriteBGAuthorizationHuman(w io.Writer, p *client.ProfileMetadata) {
	if p == nil {
		return
	}
	raw := ApprovalRawFromProfile(*p)
	mode := ApprovalMode(raw)
	fmt.Fprintln(w, "AUTHORIZATION:")
	fmt.Fprintf(w, "%sAPPROVAL:     %s\n", authDescribeIndent, mode)
	if mode == approval.WorkflowNone {
		return
	}
	if s := RequestTTL(authInt(p.Authorization, "request_hours")); s != "" {
		fmt.Fprintf(w, "%sREQUEST TTL:  %s\n", authDescribeIndent, s)
	}
	if s := GrantTTL(authInt(p.Authorization, "grant_hours")); s != "" {
		fmt.Fprintf(w, "%sGRANT TTL:    %s\n", authDescribeIndent, s)
	}
	if p.Scope != "" {
		fmt.Fprintf(w, "%sCREDENTIAL TTL: up to %s per activate (re-activate while grant valid)\n",
			authDescribeIndent, breakglass.CredentialMaxTTLDisplay(p.Scope))
	}
	writeChecksHuman(w, raw)
}

func authInt(auth map[string]interface{}, key string) int {
	if auth == nil {
		return 0
	}
	raw, ok := auth[key]
	if !ok || raw == nil {
		return 0
	}
	switch v := raw.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	default:
		return 0
	}
}

func writeChecksHuman(w io.Writer, raw json.RawMessage) {
	ca, err := approval.ParseCatalogApproval(raw)
	if err != nil || !ca.RequiresPeer {
		return
	}
	c := ca.Checks
	fmt.Fprintf(w, "%sCHECKS:\n", authDescribeIndent)
	fmt.Fprintf(w, "%sdirectory:   %t\n", authChecksIndent, c.Directory)
	fmt.Fprintf(w, "%stitle:       %t\n", authChecksIndent, c.Title)
	if c.Title {
		level := string(c.TitleLevel)
		if level == "" {
			level = string(approval.TitleLevelDefault)
		}
		fmt.Fprintf(w, "%stitle_level: %s\n", authChecksIndent, level)
	}
	fmt.Fprintf(w, "%sroot_chain:  %t\n", authChecksIndent, c.RootChain)
	fmt.Fprintf(w, "%scountry:     %t\n", authChecksIndent, c.Country)
}

// TA catalog columns
func TAApprovalColumn(a *client.Action) string {
	if a == nil {
		return ""
	}
	return ApprovalMode(a.Authorization.Approval)
}

func TARequestColumn(a *client.Action) string {
	if a == nil {
		return ""
	}
	if ApprovalMode(a.Authorization.Approval) == approval.WorkflowNone {
		return ""
	}
	return RequestTTL(a.Authorization.RequestHours)
}

func TADispatchColumn(a *client.Action) string {
	if a == nil {
		return ""
	}
	if ApprovalMode(a.Authorization.Approval) == approval.WorkflowNone {
		return ""
	}
	return DispatchTTL(a.Authorization.DispatchHours)
}

// BG catalog approval column
func BGApprovalColumn(p client.ProfileMetadata) string {
	return ApprovalMode(ApprovalRawFromProfile(p))
}
