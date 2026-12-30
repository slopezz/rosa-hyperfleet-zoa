package cli

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
)

func TestCompoundApprovalID_WhenDeploymentEnvSet_ItShouldUseCompoundidFormat(t *testing.T) {
	t.Setenv("ZOA_DEPLOYMENT", "us-east-1-eph-12f6c64e")
	got := compoundApprovalID("abc-uuid")
	want := "us-east-1-eph-12f6c64e/abc-uuid"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestWritePeerPendingHints_WhenBreakglass_ItShouldIncludeLaptopAndBoundary(t *testing.T) {
	t.Setenv("ZOA_DEPLOYMENT", "dep-1")
	var buf bytes.Buffer
	writePeerPendingHints(&buf, peerPillarBreakglass, "req-1")
	out := buf.String()
	for _, want := range []string{
		"peer approve (laptop):   zoa breakglass approve dep-1/req-1",
		"peer approve (boundary): zoa breakglass approve req-1",
		"track (boundary, optional): zoa breakglass get req-1 --wait-approval",
		"activate (boundary):        zoa breakglass activate req-1",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
}

func TestWritePeerPendingHints_WhenTA_ItShouldIncludeLaptopAndBoundary(t *testing.T) {
	t.Setenv("ZOA_DEPLOYMENT", "dep-1")
	var buf bytes.Buffer
	writePeerPendingHints(&buf, peerPillarTA, "exec-1")
	out := buf.String()
	for _, want := range []string{
		"peer approve (laptop):   zoa action approve dep-1/exec-1",
		"peer approve (boundary): zoa action approve exec-1",
		"track (boundary, optional): zoa action get exec-1 --wait-approval",
		"dispatch (boundary):        zoa action run exec-1",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
}

func TestBreakglassApprove_WhenSuccess_ItShouldPrintFeedback(t *testing.T) {
	mock := &mockClient{baseURL: "https://test/"}
	mock.approveBreakglassFn = func(_ context.Context, id string) (*client.BreakglassRequest, error) {
		if id != "79b0cb4c" {
			t.Fatalf("unexpected id %q", id)
		}
		return &client.BreakglassRequest{
			RequestID:     "79b0cb4c",
			Profile:       "kube_read",
			TargetCluster: "regional",
			Approval:      "approved",
			Status:        "pending",
		}, nil
	}
	global := newMockGlobalOpts(mock)
	var errBuf bytes.Buffer
	c, err := getClient(global)
	if err != nil {
		t.Fatal(err)
	}
	req, err := c.ApproveBreakglass(context.Background(), "79b0cb4c")
	if err != nil {
		t.Fatal(err)
	}
	printBreakglassApproveResult(&errBuf, req)
	out := errBuf.String()
	if !strings.Contains(out, "✓ approved") || !strings.Contains(out, "activate (boundary)") {
		t.Fatalf("expected approve feedback, got:\n%s", out)
	}
}

func TestListActionExecutions_WhenApprovalSet_ItShouldShowApprovalColumn(t *testing.T) {
	now := time.Now()
	mock2 := &mockClient{baseURL: "https://approval-col.test/"}
	mock2.listExecutionsFn = func(_ context.Context, _ url.Values) (*client.ExecutionList, error) {
		return &client.ExecutionList{
			Items: []client.Execution{{
				ID: "exec-1", Action: "reboot_rds_instance", TargetCluster: "regional",
				Status: "pending", Approval: "pending", Scope: "aws", Type: "write",
				CreatedAt: &now,
			}},
			Count: 1,
		}, nil
	}

	global := newMockGlobalOpts(mock2)
	opts := &actionListOpts{mine: true, limit: 20}

	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	err = listActionExecutions(context.Background(), global, opts)
	_ = w.Close()
	os.Stdout = old
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(r)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "APPROVAL") || !strings.Contains(out, "pending") {
		t.Fatalf("expected APPROVAL column, got:\n%s", out)
	}
}
