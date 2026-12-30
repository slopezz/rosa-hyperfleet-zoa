package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/output"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
)

type approvalPollConfig struct {
	interval time.Duration
	timeout  time.Duration
}

// breakglassApprovalWaitDone reports whether peer review finished (not lifecycle activate).
func breakglassApprovalWaitDone(req *client.BreakglassRequest) bool {
	if req == nil {
		return false
	}
	if req.Status == "expired" {
		return true
	}
	if req.Status == "rejected" || req.Status == "denied" {
		return true
	}
	if req.Approval != "" && req.Approval != approval.WorkflowPending {
		return true
	}
	return false
}

// executionApprovalWaitDone reports whether peer review finished for a TA execution row.
func executionApprovalWaitDone(exec *client.Execution) bool {
	if exec == nil {
		return false
	}
	if exec.Status == "expired" {
		return true
	}
	if exec.Status == "rejected" {
		return true
	}
	if exec.Approval != "" && exec.Approval != approval.WorkflowPending {
		return true
	}
	return false
}

// executionInApprovalPhase is true while peer decision or post-approve pre-dispatch.
func executionInApprovalPhase(exec *client.Execution) bool {
	if exec == nil {
		return false
	}
	if exec.Approval == approval.WorkflowPending || exec.Approval == "" {
		if exec.Status == "pending" {
			return true
		}
	}
	if exec.Approval == approval.WorkflowApproved && exec.Status == "pending" {
		return true
	}
	return false
}

func warnDeprecatedWaitFlag(legacy bool) {
	if legacy {
		fmt.Fprintln(os.Stderr, "flag --wait is deprecated for break-glass; use --wait-approval")
	}
}

func applyLegacyWaitApproval(legacy bool, waitApproval *bool) {
	if legacy && waitApproval != nil && !*waitApproval {
		*waitApproval = true
	}
}

func pollBreakglassApprovalWait(ctx context.Context, c APIClient, requestID string, cfg approvalPollConfig) (*breakglassPollResult, error) {
	start := time.Now()
	for {
		req, err := c.GetBreakglassRequest(ctx, requestID)
		if err != nil {
			clearBreakglassPollLine()
			return nil, fmt.Errorf("polling break-glass request: %w", err)
		}
		if breakglassApprovalWaitDone(req) {
			clearBreakglassPollLine()
			return &breakglassPollResult{req: req, elapsed: time.Since(start)}, nil
		}
		elapsed := time.Since(start)
		if elapsed >= cfg.timeout {
			clearBreakglassPollLine()
			return &breakglassPollResult{req: req, timedOut: true, elapsed: elapsed}, nil
		}
		if output.IsTerminal() {
			fmt.Fprintf(os.Stderr, "\r\033[K⠋ approval=%s (%s)", breakglassWorkflowApproval(req), elapsed.Round(time.Second))
		}
		select {
		case <-ctx.Done():
			clearBreakglassPollLine()
			return nil, ctx.Err()
		case <-time.After(cfg.interval):
		}
	}
}

type executionApprovalPollResult struct {
	exec     *client.Execution
	timedOut bool
	elapsed  time.Duration
}

func pollExecutionApprovalWait(ctx context.Context, c APIClient, executionID string, cfg approvalPollConfig) (*executionApprovalPollResult, error) {
	start := time.Now()
	for {
		exec, err := c.GetExecution(ctx, executionID, "")
		if err != nil {
			clearExecutionPollLine()
			return nil, fmt.Errorf("polling execution approval: %w", err)
		}
		if executionApprovalWaitDone(exec) {
			clearExecutionPollLine()
			return &executionApprovalPollResult{exec: exec, elapsed: time.Since(start)}, nil
		}
		elapsed := time.Since(start)
		if elapsed >= cfg.timeout {
			clearExecutionPollLine()
			return &executionApprovalPollResult{exec: exec, timedOut: true, elapsed: elapsed}, nil
		}
		if output.IsTerminal() {
			fmt.Fprintf(os.Stderr, "\r\033[K⠋ approval=%s (%s)", executionWorkflowApproval(exec.Approval), elapsed.Round(time.Second))
		}
		select {
		case <-ctx.Done():
			clearExecutionPollLine()
			return nil, ctx.Err()
		case <-time.After(cfg.interval):
		}
	}
}

func clearExecutionPollLine() {
	if output.IsTerminal() {
		fmt.Fprintf(os.Stderr, "\r\033[K")
	}
}

func printBreakglassApprovalWaitOutcome(req *client.BreakglassRequest, timedOut bool, elapsed time.Duration) {
	if req == nil {
		return
	}
	w := breakglassProgressWriter()
	switch {
	case req.Approval == approval.WorkflowApproved:
		fmt.Fprintf(w, "✓ approved (%s)\n", elapsed.Round(time.Second))
	case req.Status == "rejected" || req.Status == "denied":
		fmt.Fprintf(w, "✗ rejected (%s)\n", elapsed.Round(time.Second))
	case req.Status == "expired":
		fmt.Fprintf(w, "✗ expired (%s)\n", elapsed.Round(time.Second))
	case timedOut:
		fmt.Fprintf(w, "✗ approval still pending after %s\n", elapsed.Round(time.Second))
	}
}

func printExecutionApprovalWaitOutcome(exec *client.Execution, timedOut bool, elapsed time.Duration) {
	if exec == nil {
		return
	}
	switch {
	case exec.Approval == approval.WorkflowApproved:
		fmt.Fprintf(os.Stderr, "✓ approved (%s)\n", elapsed.Round(time.Second))
	case exec.Status == "rejected" || exec.Approval == approval.WorkflowRejected:
		fmt.Fprintf(os.Stderr, "✗ rejected (%s)\n", elapsed.Round(time.Second))
	case exec.Status == "expired":
		fmt.Fprintf(os.Stderr, "✗ expired (%s)\n", elapsed.Round(time.Second))
	case timedOut:
		fmt.Fprintf(os.Stderr, "✗ approval still pending after %s\n", elapsed.Round(time.Second))
	}
}

func breakglassApprovalWaitError(req *client.BreakglassRequest, timedOut bool) error {
	if req == nil {
		return fmt.Errorf("break-glass request not found after wait")
	}
	if req.Approval == approval.WorkflowApproved {
		return nil
	}
	switch req.Status {
	case "rejected", "denied":
		return fmt.Errorf("break-glass request %s was rejected", req.RequestID)
	case "expired":
		return fmt.Errorf("break-glass request %s expired before approval", req.RequestID)
	}
	if timedOut || req.Approval == approval.WorkflowPending {
		return fmt.Errorf("break-glass request %s still pending approval after wait", req.RequestID)
	}
	return fmt.Errorf("break-glass request %s approval %q after wait", req.RequestID, breakglassWorkflowApproval(req))
}

func executionApprovalWaitError(exec *client.Execution, timedOut bool) error {
	if exec == nil {
		return fmt.Errorf("execution not found after wait")
	}
	if exec.Approval == approval.WorkflowApproved {
		return nil
	}
	if exec.Status == "rejected" || exec.Approval == approval.WorkflowRejected {
		return fmt.Errorf("execution %s was rejected", exec.ID)
	}
	if exec.Status == "expired" {
		return fmt.Errorf("execution %s expired before approval", exec.ID)
	}
	if timedOut || exec.Approval == approval.WorkflowPending {
		return fmt.Errorf("execution %s still pending approval after wait", exec.ID)
	}
	return fmt.Errorf("execution %s approval %q after wait", exec.ID, executionWorkflowApproval(exec.Approval))
}

func writeExecutionDispatchHintAfterApproval(w io.Writer, executionID string) {
	fmt.Fprintf(w, "  dispatch (boundary):        zoa action run %s\n", executionID)
}

func finishExecutionApprovalWaitDisplay(global *GlobalOptions, exec *client.Execution, timedOut bool) error {
	if exec == nil {
		return nil
	}
	if global.OutputFormat == output.FormatJSON {
		return output.JSON(os.Stdout, exec)
	}
	fmt.Fprintf(os.Stderr, "✓ %s [%s]\n", exec.ID, exec.TargetCluster)
	fmt.Fprintf(os.Stderr, "  status: %s\n", executionLifecycleStatus(exec.Status))
	fmt.Fprintf(os.Stderr, "  approval: %s\n", executionWorkflowApproval(exec.Approval))
	if exec.RequestExpiresAt != "" {
		fmt.Fprintf(os.Stderr, "  request_expires: %s\n", formatBreakglassTime(exec.RequestExpiresAt))
	}
	if exec.Approval == approval.WorkflowApproved {
		writeExecutionDispatchHintAfterApproval(os.Stderr, exec.ID)
	}
	return nil
}
