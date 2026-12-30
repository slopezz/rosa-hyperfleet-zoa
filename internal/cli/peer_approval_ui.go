package cli

import (
	"fmt"
	"io"
	"os"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
)

type peerPillar int

const (
	peerPillarBreakglass peerPillar = iota
	peerPillarTA
)

// approvalDeploymentName resolves deployment for laptop compound ids (approve/reject).
func approvalDeploymentName() string {
	if d := os.Getenv("ZOA_DEPLOYMENT"); d != "" {
		return d
	}
	if d := os.Getenv("ZOA_DEPLOYMENT_NAME"); d != "" {
		return d
	}
	return "<deployment>"
}

func compoundApprovalID(rawID string) string {
	return FormatSessionID(approvalDeploymentName(), rawID)
}

func executionWorkflowApproval(approval string) string {
	if approval == "" {
		return "-"
	}
	return approval
}

func breakglassApprovalDeployment() string {
	return approvalDeploymentName()
}

func writePeerPendingHints(w io.Writer, pillar peerPillar, rawID string) {
	compound := compoundApprovalID(rawID)
	switch pillar {
	case peerPillarBreakglass:
		fmt.Fprintf(w, "  peer approve (laptop):   zoa breakglass approve %s\n", compound)
		fmt.Fprintf(w, "  peer approve (boundary): zoa breakglass approve %s\n", rawID)
		fmt.Fprintf(w, "  track (boundary, optional): zoa breakglass get %s --wait-approval\n", rawID)
		fmt.Fprintf(w, "  activate (boundary):        zoa breakglass activate %s\n", rawID)
	case peerPillarTA:
		fmt.Fprintf(w, "  peer approve (laptop):   zoa action approve %s\n", compound)
		fmt.Fprintf(w, "  peer approve (boundary): zoa action approve %s\n", rawID)
		fmt.Fprintf(w, "  track (boundary, optional): zoa action get %s --wait-approval\n", rawID)
		fmt.Fprintf(w, "  dispatch (boundary):        zoa action run %s\n", rawID)
	}
}

func printBreakglassApproveResult(w io.Writer, req *client.BreakglassRequest) {
	if req == nil || req.RequestID == "" {
		return
	}
	fmt.Fprintf(w, "✓ approved %s [%s] profile=%s · approval=%s\n",
		req.RequestID, breakglassTargetCluster(req.TargetCluster), req.Profile, breakglassWorkflowApproval(req))
	if req.GrantExpiresAt != "" {
		fmt.Fprintf(w, "  grant_expires: %s\n", formatBreakglassTime(req.GrantExpiresAt))
	}
	fmt.Fprintf(w, "  activate (boundary): zoa breakglass activate %s\n", req.RequestID)
}

func printBreakglassRejectResult(w io.Writer, req *client.BreakglassRequest) {
	if req == nil || req.RequestID == "" {
		return
	}
	fmt.Fprintf(w, "✓ rejected %s [%s] profile=%s · approval=%s · status=%s\n",
		req.RequestID, breakglassTargetCluster(req.TargetCluster), req.Profile,
		breakglassWorkflowApproval(req), breakglassLifecycleStatus(req))
}

func printExecutionApproveResult(w io.Writer, exec *client.Execution) {
	if exec == nil || exec.ID == "" {
		return
	}
	action := exec.Action
	if exec.RequestedAction != "" {
		action = exec.RequestedAction
	}
	fmt.Fprintf(w, "✓ approved %s [%s] action=%s · approval=%s\n",
		exec.ID, exec.TargetCluster, action, executionWorkflowApproval(exec.Approval))
	if exec.DispatchExpiresAt != "" {
		fmt.Fprintf(w, "  dispatch_expires: %s\n", formatBreakglassTime(exec.DispatchExpiresAt))
	}
	fmt.Fprintf(w, "  dispatch (boundary): zoa action run %s\n", exec.ID)
}

func printExecutionRejectResult(w io.Writer, exec *client.Execution) {
	if exec == nil || exec.ID == "" {
		return
	}
	fmt.Fprintf(w, "✓ rejected %s [%s] · approval=%s · status=%s\n",
		exec.ID, exec.TargetCluster, executionWorkflowApproval(exec.Approval), exec.Status)
}

func printPeerApprovalCreateResult(w io.Writer, resp *client.DispatchResponse) {
	if resp == nil {
		return
	}
	if resp.Approval == approval.WorkflowApproved {
		fmt.Fprintf(w, "  status: %s\n", executionLifecycleStatus(resp.Status))
		fmt.Fprintf(w, "  approval: approved — dispatch when ready\n")
		fmt.Fprintf(w, "  track (boundary, optional): zoa action get %s --wait-approval\n", resp.ID)
		fmt.Fprintf(w, "  dispatch (boundary):        zoa action run %s\n", resp.ID)
		return
	}
	fmt.Fprintf(w, "  status: %s\n", executionLifecycleStatus(resp.Status))
	fmt.Fprintf(w, "  approval: %s\n", executionWorkflowApproval(resp.Approval))
	if resp.RequestExpiresAt != "" {
		fmt.Fprintf(w, "  request_expires: %s\n", formatBreakglassTime(resp.RequestExpiresAt))
	}
	writePeerPendingHints(w, peerPillarTA, resp.ID)
}

func executionLifecycleStatus(status string) string {
	if status == "" {
		return "-"
	}
	return status
}
