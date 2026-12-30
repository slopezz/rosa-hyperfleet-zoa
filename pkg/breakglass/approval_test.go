package breakglass

import (
	"testing"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
)

func TestNeedsApproval_WhenPeerChecksPresent_ItShouldReturnTrue(t *testing.T) {
	auth := approval.PeerBGAuth{
		Checks: approval.Checks{
			Directory:  true,
			Title:      true,
			TitleLevel: approval.TitleLevelDefault,
			RootChain:  true,
			Country:    false,
		},
		RequestHours: 24,
		GrantHours:   4,
	}.Catalog()
	if !NeedsApproval(auth) {
		t.Fatal("expected peer approval required")
	}
}

func TestNeedsApproval_WhenApprovalNone_ItShouldReturnFalse(t *testing.T) {
	auth := approval.CatalogAuthorization{Approval: approval.WireNone}
	if NeedsApproval(auth) {
		t.Fatal("expected no peer approval")
	}
}
