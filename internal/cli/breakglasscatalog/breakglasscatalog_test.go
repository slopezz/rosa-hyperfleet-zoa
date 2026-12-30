package breakglasscatalog

import (
	"testing"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/actions"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/breakglass"
)

func TestList_WhenTargetTypeRC_ItShouldReturnKubeProfiles(t *testing.T) {
	items, err := List(actions.TargetTypeRC)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) < 3 {
		t.Fatalf("expected kube profiles on rc, got %d", len(items))
	}
	found := false
	for _, s := range items {
		if s.Name == "kube_read" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected kube_read on rc")
	}
}

func TestGet_WhenScopeMissing_ItShouldError(t *testing.T) {
	_, err := Get(actions.TargetTypeRC, "not-a-profile")
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestClientProfileFromMetadata_WhenApprovalSet_ItShouldMapAuthorization(t *testing.T) {
	meta := breakglass.ProfileMetadata{
		Name:  "kube_read",
		Scope: breakglass.ScopeKube,
		Type:  breakglass.TypeRead,
		Authorization: approval.PeerBGAuth{
			Checks: approval.Checks{
				Directory:  true,
				Title:      true,
				TitleLevel: approval.TitleLevelDefault,
				RootChain:  true,
				Country:    false,
			},
			RequestHours: 24,
			GrantHours:   4,
		}.Catalog(),
	}
	out := ClientProfileFromMetadata(meta)
	if out.Authorization["grant_hours"] != 4 {
		t.Fatalf("grant_hours: %v", out.Authorization["grant_hours"])
	}
}
