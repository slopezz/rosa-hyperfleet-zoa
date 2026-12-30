package approval

import (
	"encoding/json"
	"testing"
)

func TestParseCatalogApproval_WhenChecksObject_ItShouldRequirePeer(t *testing.T) {
	raw := json.RawMessage(`{"checks":{"directory":true,"title":true,"title_level":"default","root_chain":true,"country":false}}`)
	ca, err := ParseCatalogApproval(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !ca.RequiresPeer {
		t.Fatal("expected peer workflow")
	}
	if !ca.Checks.Title || ca.Checks.TitleLevel != TitleLevelDefault || !ca.Checks.RootChain || !ca.Checks.Directory {
		t.Fatalf("unexpected checks: %+v", ca.Checks)
	}
}

func TestApprovalChecks_UnmarshalJSON_WhenDirectoryOmitted_ItShouldDefaultTrue(t *testing.T) {
	raw := json.RawMessage(`{"title":true,"title_level":"default","root_chain":true,"country":false}`)
	var c ApprovalChecks
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	if !c.Directory {
		t.Fatal("expected directory true when key omitted")
	}
}

func TestApprovalChecks_UnmarshalJSON_WhenLegacyTitleStrict_ItShouldEnableTitleLevelStrict(t *testing.T) {
	raw := json.RawMessage(`{"directory":true,"title":"strict","root_chain":true,"country":false}`)
	var c ApprovalChecks
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	if !c.Title || c.TitleLevel != TitleLevelStrict {
		t.Fatalf("got title=%v level=%q", c.Title, c.TitleLevel)
	}
}

func TestResolvePeerPolicy_WhenStrictTitleLevel_ItShouldUseDeploymentFloor(t *testing.T) {
	peer := ResolvePeerPolicy(ApprovalChecks{
		Title:      true,
		TitleLevel: TitleLevelStrict,
		RootChain:  true,
	}, Settings{
		EnforceReviewerTitle: true,
		TitleMinLevelStrict:  "senior_principal",
	})
	if peer.RequiredTitle != "senior_principal" || !peer.EnforceTitle {
		t.Fatalf("got %+v", peer)
	}
}

func TestResolvePeerPolicy_WhenDefaultTitleLevel_ItShouldUseDeploymentFloor(t *testing.T) {
	peer := ResolvePeerPolicy(ApprovalChecks{
		Title:      true,
		TitleLevel: TitleLevelDefault,
		RootChain:  true,
	}, Settings{
		EnforceReviewerTitle: true,
		TitleMinLevelDefault: "associate",
	})
	if peer.RequiredTitle != "associate" {
		t.Fatalf("got %q", peer.RequiredTitle)
	}
}
