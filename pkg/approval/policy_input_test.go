package approval

import (
	"testing"
)

func TestBuildPolicyInput_WhenE2ESelfReview_ItShouldSkipAllEnforceChecks(t *testing.T) {
	settings := Settings{
		EnforceReviewerDirectory:  true,
		EnforceReviewerTitle:      true,
		EnforceReviewerRootChain:  true,
		EnforceReviewerCountry:    true,
		E2EOperatorUIDs:           map[string]struct{}{"seaplane-e2e": {}},
		AllowSelfApproval:         false,
	}
	peer := PeerSpec{
		EnforceDirectory: true,
		EnforceTitle:     true,
		RequiredTitle:    "senior_principal",
		EnforceRootChain: true,
		EnforceCountry:   true,
	}
	in := buildPolicyInput("seaplane-e2e", "seaplane-e2e", peer, settings, nil)
	if !in.SelfReview || !in.ReviewerIsE2EOperator {
		t.Fatalf("expected e2e self review input, got %+v", in)
	}
	if !in.SkipDirectory || !in.SkipTitle || !in.SkipRoot || !in.SkipCountry {
		t.Fatalf("expected all skips for e2e self, got %+v", in)
	}
}

func TestBuildPolicyInput_WhenE2EPeerReview_ItShouldNotSkipEnforceChecks(t *testing.T) {
	settings := Settings{
		EnforceReviewerDirectory: true,
		EnforceReviewerTitle:     true,
		E2EOperatorUIDs:            map[string]struct{}{"seaplane-e2e": {}},
	}
	peer := PeerSpec{EnforceDirectory: true, EnforceTitle: true, RequiredTitle: "principal"}
	in := buildPolicyInput("alice", "seaplane-e2e", peer, settings, Directory{})
	if in.SelfReview || in.ReviewerIsE2EOperator != true {
		t.Fatalf("expected peer e2e reviewer, got %+v", in)
	}
	if in.SkipDirectory || in.SkipTitle {
		t.Fatalf("expected enforce checks active for e2e peer, got skips %+v", in)
	}
}

func TestAllowPeerApprove_WhenE2ESelfReview_ItShouldAllowWithoutDirectoryOrTitle(t *testing.T) {
	settings := Settings{
		E2EOperatorUIDs:          map[string]struct{}{"seaplane-e2e": {}},
		EnforceReviewerDirectory: true,
		EnforceReviewerTitle:     true,
	}
	peer := PeerSpec{EnforceDirectory: true, EnforceTitle: true, RequiredTitle: "senior_principal"}
	if err := AllowPeerApprove("seaplane-e2e", "seaplane-e2e", peer, settings, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestAllowPeerApprove_WhenE2EPeerReview_ItShouldDenyWhenReviewerNotInDirectory(t *testing.T) {
	settings := Settings{
		E2EOperatorUIDs:          map[string]struct{}{"seaplane-e2e": {}},
		EnforceReviewerDirectory: true,
		EnforceReviewerTitle:     true,
	}
	peer := PeerSpec{EnforceDirectory: true, EnforceTitle: true, RequiredTitle: "principal"}
	dir := Directory{
		"alice": {UID: "alice", Title: "Software Engineer"},
	}
	err := AllowPeerApprove("alice", "seaplane-e2e", peer, settings, dir)
	pde, ok := AsPolicyDenied(err)
	if !ok {
		t.Fatalf("expected PolicyDeniedError, got %v", err)
	}
	if d := pde.Primary(); d == nil || d.Code != "reviewer_not_in_directory" {
		t.Fatalf("expected reviewer_not_in_directory, got %+v", pde.Denials)
	}
}

func TestAllowPeerApprove_WhenE2EPeerReview_ItShouldDenyTitleBelowMinimum(t *testing.T) {
	settings := Settings{
		E2EOperatorUIDs:          map[string]struct{}{"seaplane-e2e": {}},
		EnforceReviewerDirectory: true,
		EnforceReviewerTitle:     true,
	}
	peer := PeerSpec{EnforceDirectory: true, EnforceTitle: true, RequiredTitle: "principal"}
	dir := Directory{
		"alice":         {UID: "alice", Title: "Software Engineer"},
		"seaplane-e2e": {UID: "seaplane-e2e", Title: "Software Engineer"},
	}
	err := AllowPeerApprove("alice", "seaplane-e2e", peer, settings, dir)
	pde, ok := AsPolicyDenied(err)
	if !ok {
		t.Fatalf("expected PolicyDeniedError, got %v", err)
	}
	if d := pde.Primary(); d == nil || d.Code != "title_below_minimum" {
		t.Fatalf("expected title_below_minimum, got %+v", pde.Denials)
	}
}

func TestAllowPeerApprove_WhenTierEnforceOff_ItShouldFastPathDespiteStrictCatalog(t *testing.T) {
	settings := Settings{
		AllowSelfApproval:        true,
		EnforceReviewerDirectory: false,
		EnforceReviewerTitle:     false,
		EnforceReviewerRootChain: false,
		EnforceReviewerCountry:   false,
	}
	peer := PeerSpec{
		EnforceDirectory: true,
		EnforceTitle:     true,
		RequiredTitle:    "senior_principal",
		EnforceRootChain: true,
	}
	if err := AllowPeerApprove("alice", "ghost", peer, settings, Directory{}); err != nil {
		t.Fatalf("expected fast path allow, got %v", err)
	}
}

func TestAllowPeerApprove_WhenSelfAllowedButTitleInsufficient_ItShouldDeny(t *testing.T) {
	settings := Settings{
		AllowSelfApproval:        true,
		EnforceReviewerDirectory: true,
		EnforceReviewerTitle:     true,
	}
	peer := PeerSpec{EnforceDirectory: true, EnforceTitle: true, RequiredTitle: "senior_principal"}
	dir := Directory{
		"slopezma": {UID: "slopezma", Title: "Principal Software Engineer"},
	}
	err := AllowPeerApprove("slopezma", "slopezma", peer, settings, dir)
	pde, ok := AsPolicyDenied(err)
	if !ok {
		t.Fatalf("expected PolicyDeniedError, got %v", err)
	}
	if d := pde.Primary(); d == nil || d.Code != "title_below_minimum" {
		t.Fatalf("expected title_below_minimum, got %+v", pde.Denials)
	}
}