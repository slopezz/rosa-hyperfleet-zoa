package approval

import "encoding/json"

// CatalogAuthorization is the catalog authorization block shared by break-glass profiles and trusted actions.
type CatalogAuthorization struct {
	Approval      json.RawMessage `json:"approval"`
	RequestHours  int             `json:"request_hours,omitempty"`
	GrantHours    int             `json:"grant_hours,omitempty"`
	DispatchHours int             `json:"dispatch_hours,omitempty"`
	PageOnRequest bool            `json:"page_on_request,omitempty"`
}

// Checks is catalog authorization.approval.checks (peer workflow).
type Checks = ApprovalChecks

// WireNone is catalog authorization.approval when no peer workflow applies (JSON "none").
var WireNone = json.RawMessage(`"none"`)

// PeerBGAuth is break-glass peer authorization at catalog registration (one field per line).
type PeerBGAuth struct {
	Checks        Checks
	RequestHours  int
	GrantHours    int
	PageOnRequest bool
}

// Catalog materializes wire authorization for profile metadata.
func (p PeerBGAuth) Catalog() CatalogAuthorization {
	return CatalogAuthorization{
		Approval:      mustWirePeer(p.Checks),
		RequestHours:  p.RequestHours,
		GrantHours:    p.GrantHours,
		PageOnRequest: p.PageOnRequest,
	}
}

// PeerTAAuth is trusted-action peer authorization at catalog registration (one field per line).
type PeerTAAuth struct {
	Checks        Checks
	RequestHours  int
	DispatchHours int
}

// Catalog materializes wire authorization for action metadata.
func (p PeerTAAuth) Catalog() CatalogAuthorization {
	return CatalogAuthorization{
		Approval:      mustWirePeer(p.Checks),
		RequestHours:  p.RequestHours,
		DispatchHours: p.DispatchHours,
	}
}

// MustWirePeer builds authorization.approval JSON only.
func MustWirePeer(checks Checks) json.RawMessage {
	return mustWirePeer(checks)
}

func mustWirePeer(checks Checks) json.RawMessage {
	raw, err := wirePeerApproval(checks)
	if err != nil {
		panic("approval: wire peer checks: " + err.Error())
	}
	return raw
}

func wirePeerApproval(checks Checks) (json.RawMessage, error) {
	if err := checks.validate(); err != nil {
		return nil, err
	}
	wire := struct {
		Checks Checks `json:"checks"`
	}{Checks: checks}
	return json.Marshal(wire)
}
