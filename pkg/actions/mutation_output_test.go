package actions

import "testing"

func TestMutationOutput_WhenNamespaceSet_ItShouldIncludeNamespace(t *testing.T) {
	out := MutationOutput("deployment", "app", "restarted", "restarted", "ns", map[string]any{
		"rollout_ready": true,
	})
	if out["namespace"] != "ns" {
		t.Fatalf("namespace=%v", out["namespace"])
	}
	if out["rollout_ready"] != true {
		t.Fatalf("rollout_ready=%v", out["rollout_ready"])
	}
}

func TestMutationOutput_WhenAWS_ItShouldOmitNamespace(t *testing.T) {
	out := MutationOutput("rds-db-instance", "mydb", "reboot_requested", "rebooting", "", nil)
	if _, ok := out["namespace"]; ok {
		t.Fatal("expected no namespace key")
	}
}