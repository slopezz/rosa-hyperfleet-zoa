package approval

import (
	"context"
	"fmt"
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
	if reviewer == "" {
		return fmt.Errorf("missing reviewer")
	}
	in := buildPolicyInput(operator, reviewer, peer, settings, dir)
	if in.ReviewerIsE2EOperator && in.SelfReview {
		return nil
	}
	if in.SelfReview && !in.Settings.AllowSelfApproval {
		return ErrSelfApprovalNotAllow
	}
	if in.SkipDirectory && in.SkipTitle && in.SkipRoot && in.SkipCountry {
		return nil
	}
	if !in.SkipDirectory && dir == nil {
		return fmt.Errorf("approval directory unavailable")
	}
	decision, err := evalPolicyRego(context.Background(), in)
	if err != nil {
		return err
	}
	if decision.Allow {
		return nil
	}
	if len(decision.Deny) > 0 {
		pde := &PolicyDeniedError{Denials: decision.Deny}
		if d := pde.Primary(); d != nil && d.Code == "self_approval_not_allowed" {
			return ErrSelfApprovalNotAllow
		}
		return pde
	}
	return ErrPolicyDenied
}
