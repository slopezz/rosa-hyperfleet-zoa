package approval

import (
	"context"
	"fmt"
	"log/slog"
)

// PolicyInput is eval input for peer approve (reject uses same directory/title rules when enforced).
type PolicyInput struct {
	Operator string
	Reviewer string
	Peer     PeerSpec
	Settings Settings

	SelfReview            bool
	ReviewerIsE2EOperator bool
	SkipDirectory         bool
	SkipTitle             bool
	SkipRoot              bool
	SkipCountry           bool

	Directory Directory
}

func buildPolicyInput(operator, reviewer string, peer PeerSpec, settings Settings, dir Directory) PolicyInput {
	in := PolicyInput{
		Operator:   operator,
		Reviewer:   reviewer,
		Peer:       peer,
		Settings:   settings,
		Directory:  dir,
		SelfReview: operator != "" && operator == reviewer,
	}
	if _, ok := settings.E2EOperatorUIDs[reviewer]; ok {
		in.ReviewerIsE2EOperator = true
	}
	if in.ReviewerIsE2EOperator && in.SelfReview {
		in.SkipDirectory = true
		in.SkipTitle = true
		in.SkipRoot = true
		in.SkipCountry = true
		return in
	}
	if !settings.EnforceReviewerDirectory || !peer.EnforceDirectory {
		in.SkipDirectory = true
	}
	if !settings.EnforceReviewerTitle || !peer.EnforceTitle {
		in.SkipTitle = true
	}
	if !settings.EnforceReviewerRootChain || !peer.EnforceRootChain {
		in.SkipRoot = true
	}
	if !settings.EnforceReviewerCountry || !peer.EnforceCountry {
		in.SkipCountry = true
	}
	return in
}

// AllowPeerApprove evaluates whether reviewer may approve operator's pending request.
// Returns nil when allowed, *PolicyDeniedError when Rego denies, or another error.
func AllowPeerApprove(operator, reviewer string, peer PeerSpec, settings Settings, dir Directory) error {
	return allowPeerApprove(nil, operator, reviewer, peer, settings, dir)
}

func allowPeerApprove(log *slog.Logger, operator, reviewer string, peer PeerSpec, settings Settings, dir Directory) error {
	if reviewer == "" {
		return fmt.Errorf("missing reviewer")
	}
	in := buildPolicyInput(operator, reviewer, peer, settings, dir)
	if in.ReviewerIsE2EOperator && in.SelfReview {
		logPeerPolicyDecision(log, in, "e2e_operator_self_bypass", false, true, nil)
		return nil
	}
	if in.SelfReview && !in.Settings.AllowSelfApproval {
		logPeerPolicyDecision(log, in, "self_approval_not_allowed", false, false, []string{"self_approval_not_allowed"})
		return ErrSelfApprovalNotAllow
	}
	if in.SkipDirectory && in.SkipTitle && in.SkipRoot && in.SkipCountry {
		logPeerPolicyDecision(log, in, "checks_disabled_fast_path", false, true, nil)
		return nil
	}
	if !in.SkipDirectory && dir == nil {
		return fmt.Errorf("approval directory unavailable")
	}
	decision, err := evalPolicyRego(context.Background(), in)
	if err != nil {
		if log != nil {
			log.Error("approval rego eval failed",
				"operator", operator,
				"reviewer", reviewer,
				"self_review", in.SelfReview,
				"error", err,
			)
		}
		return err
	}
	if decision.Allow {
		logPeerPolicyDecision(log, in, "rego_allow", true, true, nil)
		return nil
	}
	denyCodes := denialCodes(decision.Deny)
	logPeerPolicyDecision(log, in, "rego_deny", true, false, denyCodes)
	if len(decision.Deny) > 0 {
		pde := &PolicyDeniedError{Denials: decision.Deny}
		if d := pde.Primary(); d != nil && d.Code == "self_approval_not_allowed" {
			return ErrSelfApprovalNotAllow
		}
		return pde
	}
	return ErrPolicyDenied
}
