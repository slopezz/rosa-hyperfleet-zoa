package cli

import "testing"

func TestPreparePeerDecisionClient_WhenLaptopCompoundIDAndAPIURLEnv_ItShouldForceAccess(t *testing.T) {
	t.Setenv("ECS_CONTAINER_METADATA_URI_V4", "")
	global := &GlobalOptions{APIURL: "https://api.example.test"}
	preparePeerDecisionClient(global, "us-east-1-eph-abc/fa1aa4b7-80cc-4502-87e5-8353bcad0ee1")
	if global.APIURL != "" {
		t.Fatalf("APIURL = %q, want cleared for laptop compound approve", global.APIURL)
	}
	if global.Deployment != "us-east-1-eph-abc" {
		t.Fatalf("Deployment = %q", global.Deployment)
	}
}

func TestPeerDecisionPathID_WhenCompound_ItShouldReturnRawUUID(t *testing.T) {
	raw := peerDecisionPathID("us-east-1-eph-12f6c64e/fa1aa4b7-80cc-4502-87e5-8353bcad0ee1")
	if raw != "fa1aa4b7-80cc-4502-87e5-8353bcad0ee1" {
		t.Fatalf("raw id = %q", raw)
	}
}

func TestPreparePeerDecisionClient_WhenBareUUID_ItShouldKeepAPIURL(t *testing.T) {
	t.Setenv("ECS_CONTAINER_METADATA_URI_V4", "")
	global := &GlobalOptions{APIURL: "https://api.example.test"}
	preparePeerDecisionClient(global, "fa1aa4b7-80cc-4502-87e5-8353bcad0ee1")
	if global.APIURL == "" {
		t.Fatal("APIURL cleared for bare uuid")
	}
}