package api

import "testing"

func TestTrustedActionAuditPath_WhenActionAndSuffix_ItShouldMatchBreakglassShape(t *testing.T) {
	got := trustedActionAuditPath("reboot_rds_instance", "approve")
	want := V0Prefix + "/trusted-actions/reboot_rds_instance/approve"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestTrustedActionAuditPath_WhenActionEmpty_ItShouldUsePlaceholder(t *testing.T) {
	got := trustedActionAuditPath("", "reject")
	want := V0Prefix + "/trusted-actions/_/reject"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}