package cli

import (
	"testing"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
)

func TestBreakglassApprovalWaitDone_WhenApprovedPending_ItShouldBeDone(t *testing.T) {
	req := &client.BreakglassRequest{Approval: approval.WorkflowApproved, Status: "pending"}
	if !breakglassApprovalWaitDone(req) {
		t.Fatal("expected approval wait done when approved")
	}
}

func TestBreakglassApprovalWaitDone_WhenPeerPending_ItShouldNotBeDone(t *testing.T) {
	req := &client.BreakglassRequest{Approval: approval.WorkflowPending, Status: "pending"}
	if breakglassApprovalWaitDone(req) {
		t.Fatal("expected not done while approval pending")
	}
}

func TestExecutionApprovalWaitDone_WhenRejected_ItShouldBeDone(t *testing.T) {
	exec := &client.Execution{Approval: approval.WorkflowRejected, Status: "rejected"}
	if !executionApprovalWaitDone(exec) {
		t.Fatal("expected done on reject")
	}
}

func TestExecutionInApprovalPhase_WhenApprovedNotDispatched_ItShouldBeInPhase(t *testing.T) {
	exec := &client.Execution{Approval: approval.WorkflowApproved, Status: "pending"}
	if !executionInApprovalPhase(exec) {
		t.Fatal("expected approval phase before dispatch")
	}
}

func TestIsAwaitingPeerApproval_WhenApproved_ItShouldBeFalse(t *testing.T) {
	resp := &client.DispatchResponse{Status: "pending", Approval: approval.WorkflowApproved}
	if isAwaitingPeerApproval(resp) {
		t.Fatal("approved row should not be awaiting peer")
	}
}

func TestIsAwaitingPeerApproval_WhenPending_ItShouldBeTrue(t *testing.T) {
	resp := &client.DispatchResponse{Status: "pending", Approval: approval.WorkflowPending, ApprovalRequired: true}
	if !isAwaitingPeerApproval(resp) {
		t.Fatal("expected awaiting peer")
	}
}
