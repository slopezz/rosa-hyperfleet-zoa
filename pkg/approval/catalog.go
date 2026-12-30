package approval

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Workflow column values on Dynamo rows.
const (
	WorkflowNone     = "none"
	WorkflowPending  = "pending"
	WorkflowApproved = "approved"
	WorkflowRejected = "rejected"
)

// TitleLevel selects which deployment title-min env applies when checks.title is true.
type TitleLevel string

const (
	TitleLevelDefault TitleLevel = "default"
	TitleLevelStrict  TitleLevel = "strict"
)

// ApprovalChecks is catalog authorization.approval.checks when peer workflow applies.
type ApprovalChecks struct {
	Directory  bool       `json:"directory"`
	Title      bool       `json:"title"`
	TitleLevel TitleLevel `json:"title_level,omitempty"`
	RootChain  bool       `json:"root_chain"`
	Country    bool       `json:"country"`
}

// CatalogApproval is the parsed authorization.approval field.
type CatalogApproval struct {
	RequiresPeer bool
	Checks       ApprovalChecks
}

// PeerSpec is the resolved peer policy passed to Rego (deployment env + catalog checks).
type PeerSpec struct {
	RequiredTitle    string
	RequiredCountry  string
	EnforceDirectory bool
	EnforceTitle     bool
	EnforceRootChain bool
	EnforceCountry   bool
}

// ParseCatalogApproval unmarshals authorization.approval ("none" or peer object with checks).
func ParseCatalogApproval(raw json.RawMessage) (CatalogApproval, error) {
	raw = json.RawMessage(strings.TrimSpace(string(raw)))
	if len(raw) == 0 || string(raw) == "null" {
		return CatalogApproval{}, nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		switch strings.TrimSpace(strings.ToLower(s)) {
		case "", "none":
			return CatalogApproval{}, nil
		default:
			return CatalogApproval{}, fmt.Errorf("approval: unknown scalar %q", s)
		}
	}
	var wire struct {
		Checks        *ApprovalChecks `json:"checks"`
		RequiredTitle string          `json:"required_title"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return CatalogApproval{}, fmt.Errorf("approval: %w", err)
	}
	if wire.Checks != nil {
		if err := wire.Checks.validate(); err != nil {
			return CatalogApproval{}, err
		}
		return CatalogApproval{RequiresPeer: true, Checks: *wire.Checks}, nil
	}
	// Legacy catalog rows (migration): map required_title keyword to default-tier title check.
	if strings.TrimSpace(wire.RequiredTitle) == "" {
		return CatalogApproval{}, fmt.Errorf("approval: peer object requires checks or required_title")
	}
	return CatalogApproval{
		RequiresPeer: true,
		Checks: ApprovalChecks{
			Directory:  true,
			Title:      true,
			TitleLevel: TitleLevelDefault,
			RootChain:  true,
		},
	}, nil
}

// UnmarshalJSON accepts checks.title as bool or "default" | "strict", plus title bool + title_level.
func (c *ApprovalChecks) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	if _, ok := raw["directory"]; ok {
		if err := json.Unmarshal(raw["directory"], &c.Directory); err != nil {
			return err
		}
	} else {
		c.Directory = true
	}
	if v, ok := raw["root_chain"]; ok {
		if err := json.Unmarshal(v, &c.RootChain); err != nil {
			return err
		}
	}
	if v, ok := raw["country"]; ok {
		if err := json.Unmarshal(v, &c.Country); err != nil {
			return err
		}
	}
	if v, ok := raw["title_level"]; ok {
		if err := json.Unmarshal(v, &c.TitleLevel); err != nil {
			return err
		}
	}

	if titleRaw, ok := raw["title"]; ok {
		switch string(titleRaw) {
		case "false":
			c.Title = false
		case "true":
			c.Title = true
		default:
			var legacy string
			if err := json.Unmarshal(titleRaw, &legacy); err != nil {
				return fmt.Errorf("approval: checks.title: %w", err)
			}
			switch strings.ToLower(strings.TrimSpace(legacy)) {
			case titleLevelString(TitleLevelDefault):
				c.Title = true
				c.TitleLevel = TitleLevelDefault
			case titleLevelString(TitleLevelStrict):
				c.Title = true
				c.TitleLevel = TitleLevelStrict
			default:
				return fmt.Errorf("approval: checks.title must be false, true, default, or strict, got %q", legacy)
			}
		}
	} else {
		c.Title = false
	}

	if c.Title && c.TitleLevel == "" {
		c.TitleLevel = TitleLevelDefault
	}
	return nil
}

// MarshalJSON emits title bool and title_level when title is enabled.
func (c ApprovalChecks) MarshalJSON() ([]byte, error) {
	type wire struct {
		Directory  bool       `json:"directory"`
		Title      bool       `json:"title"`
		TitleLevel TitleLevel `json:"title_level,omitempty"`
		RootChain  bool       `json:"root_chain"`
		Country    bool       `json:"country"`
	}
	out := wire{
		Directory: c.Directory,
		Title:     c.Title,
		RootChain: c.RootChain,
		Country:   c.Country,
	}
	if c.Title {
		out.TitleLevel = c.TitleLevel
		if out.TitleLevel == "" {
			out.TitleLevel = TitleLevelDefault
		}
	}
	return json.Marshal(out)
}

func titleLevelString(l TitleLevel) string {
	return strings.ToLower(strings.TrimSpace(string(l)))
}

func (c *ApprovalChecks) validate() error {
	if c.Title {
		switch c.TitleLevel {
		case TitleLevelDefault, TitleLevelStrict, "":
			if c.TitleLevel == "" {
				c.TitleLevel = TitleLevelDefault
			}
		default:
			return fmt.Errorf("approval: checks.title_level must be default or strict, got %q", c.TitleLevel)
		}
	}
	return nil
}

// ResolvePeerPolicy merges catalog checks with deployment Settings (title floors from Lambda env).
func ResolvePeerPolicy(checks ApprovalChecks, s Settings) PeerSpec {
	peer := PeerSpec{
		EnforceDirectory: checks.Directory,
		EnforceTitle:     checks.Title,
		EnforceRootChain: checks.RootChain,
		EnforceCountry:   checks.Country,
	}
	if s.EnforceReviewerTitle && checks.Title {
		switch checks.TitleLevel {
		case TitleLevelStrict:
			peer.RequiredTitle = normalizeLevelKeyword(s.TitleMinLevelStrict)
		default:
			peer.RequiredTitle = normalizeLevelKeyword(s.TitleMinLevelDefault)
		}
	}
	if checks.Country && s.EnforceReviewerCountry && strings.TrimSpace(s.RequiredCountry) != "" {
		peer.RequiredCountry = strings.TrimSpace(s.RequiredCountry)
	}
	return peer
}

func normalizeLevelKeyword(level string) string {
	level = strings.TrimSpace(strings.ToLower(level))
	level = strings.ReplaceAll(level, "-", "_")
	switch level {
	case "senior_principal":
		return "senior_principal"
	case "senior_distinguished":
		return "senior_distinguished"
	default:
		return level
	}
}

// NeedsWorkflow reports whether catalog metadata requires peer approval before activate/dispatch.
func NeedsWorkflow(ca CatalogApproval) bool {
	return ca.RequiresPeer
}

// JSONApprovalNone is catalog authorization.approval when no peer workflow applies.
var JSONApprovalNone = WireNone

// MustNone returns JSONApprovalNone (tests only).
func MustNone() json.RawMessage {
	return JSONApprovalNone
}
