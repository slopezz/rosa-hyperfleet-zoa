package cli

import "testing"

func TestResolveAccessDeployment_WhenAPIURLSet_ItShouldNotRequireDeployment(t *testing.T) {
	g := &GlobalOptions{APIURL: "https://api.example"}
	if err := resolveAccessDeployment(g, ""); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestResolveAccessDeployment_WhenLaptopWithoutDeployment_ItShouldFail(t *testing.T) {
	g := &GlobalOptions{}
	if err := resolveAccessDeployment(g, ""); err == nil {
		t.Fatal("expected error without deployment on laptop")
	}
}

func TestResolveAccessDeployment_WhenPositional_ItShouldSetDeployment(t *testing.T) {
	g := &GlobalOptions{}
	if err := resolveAccessDeployment(g, "us-east-1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if g.Deployment != "us-east-1" {
		t.Fatalf("got deployment %q", g.Deployment)
	}
}
