package approval

import (
	"errors"
	"testing"
)

func TestAllowPeerApprove_WhenE2ESelfReview_ItShouldAllowWithoutDirectory(t *testing.T) {
	settings := Settings{
		E2EOperatorUIDs: map[string]struct{}{"seaplane-e2e": {}},
	}
	if err := AllowPeerApprove("seaplane-e2e", "seaplane-e2e", PeerSpec{EnforceTitle: true, RequiredTitle: "Principal"}, settings, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestAllowPeerApprove_WhenSelfReviewWithoutTierGate_ItShouldDeny(t *testing.T) {
	settings := Settings{}
	err := AllowPeerApprove("alice", "alice", PeerSpec{EnforceTitle: true, RequiredTitle: "Associate"}, settings, Directory{
		"alice": {UID: "alice", Title: "Associate Software Engineer"},
	})
	if !errors.Is(err, ErrSelfApprovalNotAllow) {
		t.Fatalf("expected ErrSelfApprovalNotAllow, got %v", err)
	}
}

func TestAllowPeerApprove_WhenPrincipalRequired_ItShouldAllowPrincipalReviewer(t *testing.T) {
	dir := Directory{
		"alice": {UID: "alice", Title: "Software Engineer"},
		"bob":   {UID: "bob", Title: "Principal Software Engineer"},
	}
	settings := Settings{EnforceReviewerDirectory: true, EnforceReviewerTitle: true}
	peer := PeerSpec{EnforceDirectory: true, EnforceTitle: true, RequiredTitle: "Principal"}
	if err := AllowPeerApprove("alice", "bob", peer, settings, dir); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestAllowPeerApprove_WhenSelfReviewAllowed_ItShouldDenyTitleBelowMinimum(t *testing.T) {
	dir := Directory{
		"slopezma": {UID: "slopezma", Title: "Principal Software Engineer"},
	}
	settings := Settings{
		AllowSelfApproval:        true,
		EnforceReviewerDirectory: true,
		EnforceReviewerTitle:     true,
	}
	peer := PeerSpec{EnforceDirectory: true, EnforceTitle: true, RequiredTitle: "senior_principal"}
	err := AllowPeerApprove("slopezma", "slopezma", peer, settings, dir)
	pde, ok := AsPolicyDenied(err)
	if !ok {
		t.Fatalf("expected PolicyDeniedError, got %v", err)
	}
	if d := pde.Primary(); d == nil || d.Code != "title_below_minimum" {
		t.Fatalf("expected title_below_minimum, got %+v", pde.Denials)
	}
}

func TestAllowPeerApprove_WhenPrincipalRequired_ItShouldDenySeniorOnly(t *testing.T) {
	dir := Directory{
		"alice": {UID: "alice", Title: "Software Engineer"},
		"bob":   {UID: "bob", Title: "Senior Software Engineer"},
	}
	settings := Settings{EnforceReviewerDirectory: true, EnforceReviewerTitle: true}
	peer := PeerSpec{EnforceDirectory: true, EnforceTitle: true, RequiredTitle: "Principal"}
	err := AllowPeerApprove("alice", "bob", peer, settings, dir)
	pde, ok := AsPolicyDenied(err)
	if !ok {
		t.Fatalf("expected PolicyDeniedError, got %v", err)
	}
	if d := pde.Primary(); d == nil || d.Code != "title_below_minimum" {
		t.Fatalf("expected title_below_minimum, got %+v", pde.Denials)
	}
}
