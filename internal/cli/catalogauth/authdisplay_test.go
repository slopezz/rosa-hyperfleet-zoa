package catalogauth

import (
	"bytes"
	"strings"
	"testing"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
)

func TestApprovalMode_WhenWireNone_ItShouldReturnNone(t *testing.T) {
	if got := ApprovalMode(approval.WireNone); got != "none" {
		t.Fatalf("got %q", got)
	}
}

func TestApprovalMode_WhenPeerChecks_ItShouldReturnPeer(t *testing.T) {
	raw := approval.PeerTAAuth{
		Checks: approval.Checks{Directory: true, Title: true, RootChain: true},
	}.Catalog().Approval
	if got := ApprovalMode(raw); got != "peer" {
		t.Fatalf("got %q", got)
	}
}

func TestApprovalRawFromProfile_WhenJSONRawMessage_ItShouldParsePeer(t *testing.T) {
	p := client.ProfileMetadata{
		Authorization: map[string]interface{}{
			"approval": approval.PeerBGAuth{
				Checks: approval.Checks{Directory: true, Title: true, RootChain: true},
			}.Catalog().Approval,
		},
	}
	if got := BGApprovalColumn(p); got != "peer" {
		t.Fatalf("got %q", got)
	}
}

func TestWriteTAAuthorizationHuman_WhenPeer_ItShouldNestUnderAuthorization(t *testing.T) {
	peer := approval.PeerTAAuth{
		Checks: approval.Checks{
			Directory:  true,
			Title:      true,
			TitleLevel: approval.TitleLevelStrict,
			RootChain:  true,
			Country:    false,
		},
		RequestHours:  24,
		DispatchHours: 4,
	}.Catalog()
	var buf bytes.Buffer
	WriteTAAuthorizationHuman(&buf, client.ActionAuthorization{
		Approval:      peer.Approval,
		RequestHours:  peer.RequestHours,
		DispatchHours: peer.DispatchHours,
	})
	out := buf.String()
	if !strings.Contains(out, "AUTHORIZATION:\n  APPROVAL:     peer\n") {
		t.Fatalf("missing nested approval block:\n%s", out)
	}
	if !strings.Contains(out, "  DISPATCH TTL: 4h\n") {
		t.Fatalf("missing dispatch ttl:\n%s", out)
	}
	if !strings.Contains(out, "  CHECKS:\n") || !strings.Contains(out, "    title_level: strict\n") {
		t.Fatalf("missing nested checks:\n%s", out)
	}
}

func TestWriteTAAuthorizationHuman_WhenNone_ItShouldOnlyShowApprovalUnderAuthorization(t *testing.T) {
	var buf bytes.Buffer
	WriteTAAuthorizationHuman(&buf, client.ActionAuthorization{Approval: approval.WireNone})
	out := buf.String()
	if out != "AUTHORIZATION:\n  APPROVAL:     none\n" {
		t.Fatalf("got:\n%s", out)
	}
}
