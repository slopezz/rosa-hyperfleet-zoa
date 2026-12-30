package approval

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/open-policy-agent/opa/v1/rego"
)

//go:embed rego/*.rego
var regoPolicyFS embed.FS

const regoDecisionQuery = `{
	"allow": data.zoa.approval.allow,
	"deny": data.zoa.approval.deny
}`

var preparedEval *rego.PreparedEvalQuery

func init() {
	policy, err := regoPolicyFS.ReadFile("rego/policy.rego")
	if err != nil {
		panic(fmt.Errorf("approval rego: read policy: %w", err))
	}
	r := rego.New(
		rego.Query(regoDecisionQuery),
		rego.Module("zoa/approval/policy.rego", string(policy)),
	)
	prepared, err := r.PrepareForEval(context.Background())
	if err != nil {
		panic(fmt.Errorf("approval rego: prepare: %w", err))
	}
	preparedEval = &prepared
}

type regoDirectoryEntry struct {
	UID     string `json:"uid"`
	Title   string `json:"title"`
	Manager string `json:"manager"`
	C       string `json:"c"`
}

type regoPeer struct {
	RequiredTitle  string `json:"required_title"`
	EnforceTitle   bool   `json:"enforce_title"`
	EnforceCountry bool   `json:"enforce_country"`
}

type regoSettings struct {
	AllowSelfApproval        bool     `json:"allow_self_approval"`
	ReviewerIsE2EOperator    bool     `json:"reviewer_is_e2e_operator"`
	EnforceReviewerDirectory bool     `json:"enforce_reviewer_directory"`
	EnforceReviewerRootChain bool     `json:"enforce_reviewer_root_chain"`
	ReviewerReachesRoot      bool     `json:"reviewer_reaches_root"`
	RequiredCountry          string   `json:"required_country"`
	RootApproverUIDs         []string `json:"root_approver_uids"`
	FastPath                 bool     `json:"fast_path"`
}

type regoInput struct {
	Operator   string                        `json:"operator"`
	Reviewer   string                        `json:"reviewer"`
	SelfReview bool                          `json:"self_review"`
	Peer       regoPeer                      `json:"peer"`
	Settings   regoSettings                  `json:"settings"`
	Directory  map[string]regoDirectoryEntry `json:"directory"`
}

type regoDecision struct {
	Allow bool     `json:"allow"`
	Deny  []Denial `json:"deny"`
}

func policyInputToRego(in PolicyInput) regoInput {
	rootUIDs := make([]string, 0, len(in.Settings.RootApproverUIDs))
	for uid := range in.Settings.RootApproverUIDs {
		rootUIDs = append(rootUIDs, uid)
	}

	dir := map[string]regoDirectoryEntry{}
	if in.Directory != nil {
		for k, v := range in.Directory {
			dir[k] = regoDirectoryEntry{
				UID:     v.UID,
				Title:   v.Title,
				Manager: v.Manager,
				C:       v.Country,
			}
		}
	}

	requiredTitle := strings.TrimSpace(in.Peer.RequiredTitle)
	enforceTitle := in.Settings.EnforceReviewerTitle && !in.SkipTitle && requiredTitle != ""
	enforceCountry := in.Settings.EnforceReviewerCountry && !in.SkipCountry && strings.TrimSpace(in.Peer.RequiredCountry) != ""

	fastPath := in.SkipDirectory && in.SkipTitle && in.SkipRoot && in.SkipCountry

	reviewerReachesRoot := true
	if in.Settings.EnforceReviewerRootChain && !in.SkipRoot && in.Directory != nil && in.Reviewer != "" {
		reviewerReachesRoot = managerChainReachesRoot(in.Directory, in.Reviewer, in.Settings.RootApproverUIDs)
	}

	enforceDirectory := in.Settings.EnforceReviewerDirectory && !in.SkipDirectory
	enforceRoot := in.Settings.EnforceReviewerRootChain && !in.SkipRoot

	return regoInput{
		Operator:   in.Operator,
		Reviewer:   in.Reviewer,
		SelfReview: in.SelfReview,
		Peer: regoPeer{
			RequiredTitle:  requiredTitle,
			EnforceTitle:   enforceTitle,
			EnforceCountry: enforceCountry,
		},
		Settings: regoSettings{
			AllowSelfApproval:        in.Settings.AllowSelfApproval,
			ReviewerIsE2EOperator:    in.ReviewerIsE2EOperator,
			EnforceReviewerDirectory: enforceDirectory,
			EnforceReviewerRootChain: enforceRoot,
			ReviewerReachesRoot:      reviewerReachesRoot,
			RequiredCountry:          strings.TrimSpace(in.Settings.RequiredCountry),
			RootApproverUIDs:         rootUIDs,
			FastPath:                 fastPath,
		},
		Directory: dir,
	}
}

func evalPolicyRego(ctx context.Context, in PolicyInput) (regoDecision, error) {
	rs, err := preparedEval.Eval(ctx, rego.EvalInput(policyInputToRego(in)))
	if err != nil {
		return regoDecision{}, fmt.Errorf("approval rego eval: %w", err)
	}
	if len(rs) == 0 || len(rs[0].Expressions) == 0 {
		return regoDecision{}, nil
	}
	raw, err := json.Marshal(rs[0].Expressions[0].Value)
	if err != nil {
		return regoDecision{}, fmt.Errorf("approval rego: marshal result: %w", err)
	}
	var out regoDecision
	if err := json.Unmarshal(raw, &out); err != nil {
		return regoDecision{}, fmt.Errorf("approval rego: decode result: %w", err)
	}
	return decodeDenySet(out), nil
}

func decodeDenySet(d regoDecision) regoDecision {
	if len(d.Deny) == 0 {
		return d
	}
	flat := make([]Denial, 0, len(d.Deny))
	for _, item := range d.Deny {
		if item.Code != "" {
			flat = append(flat, item)
			continue
		}
		b, err := json.Marshal(item)
		if err != nil {
			continue
		}
		var asMap map[string]string
		if json.Unmarshal(b, &asMap) == nil && asMap["code"] != "" {
			flat = append(flat, Denial{Code: asMap["code"], Reason: asMap["reason"]})
		}
	}
	d.Deny = flat
	return d
}
