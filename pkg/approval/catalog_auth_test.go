package approval

import (
	"encoding/json"
	"testing"
)

func TestWireNone_WhenMarshaledInCatalog_ItShouldEmitApprovalNone(t *testing.T) {
	raw, err := json.Marshal(CatalogAuthorization{Approval: WireNone})
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Approval string `json:"approval"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Approval != "none" {
		t.Fatalf("approval=%q want none", wire.Approval)
	}
}

func TestMustWirePeer_WhenParsed_ItShouldMatchChecks(t *testing.T) {
	raw := MustWirePeer(ApprovalChecks{
		Directory:  true,
		Title:      true,
		TitleLevel: TitleLevelStrict,
		RootChain:  true,
		Country:    false,
	})
	ca, err := ParseCatalogApproval(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !ca.RequiresPeer || !ca.Checks.Title || ca.Checks.TitleLevel != TitleLevelStrict || !ca.Checks.RootChain || ca.Checks.Country {
		t.Fatalf("unexpected parsed approval: %+v", ca)
	}
}
