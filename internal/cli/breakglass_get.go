package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/cli/parambind"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/output"
)

func newBreakglassGetCommand(global *GlobalOptions) *cobra.Command {
	var waitApproval, waitLegacy bool
	var waitTimeout, pollInterval time.Duration
	cmd := &cobra.Command{
		Use:   "get <request-id>",
		Short: "Get a break-glass request",
		Long:  `Get request status (stdout metadata, like zoa action get). With --wait-approval, poll until the peer decision (approval column) or request expiry. Does not activate — use zoa breakglass activate after approval=approved.`,
		Example: `  zoa breakglass get <request-id>
  zoa breakglass get <request-id> --wait-approval
  zoa breakglass get <request-id> --wait-approval --wait-timeout 10m`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			warnDeprecatedWaitFlag(waitLegacy)
			applyLegacyWaitApproval(waitLegacy, &waitApproval)
			return breakglassGet(cmd.Context(), global, args[0], breakglassGetOpts{
				waitApproval:     waitApproval,
				waitTimeout:      waitTimeout,
				waitPollInterval: pollInterval,
			})
		},
	}
	cmd.Flags().BoolVar(&waitApproval, "wait-approval", false, parambind.RequestFlagHelp("wait-approval"))
	cmd.Flags().BoolVar(&waitLegacy, "wait", false, "Deprecated: use --wait-approval")
	cmd.Flags().DurationVar(&waitTimeout, "wait-timeout", 5*time.Minute, parambind.RequestFlagHelp("wait-timeout"))
	cmd.Flags().DurationVar(&pollInterval, "wait-poll-interval", 30*time.Second, parambind.RequestFlagHelp("wait-poll-interval"))
	return cmd
}

type breakglassGetOpts struct {
	waitApproval     bool
	waitTimeout      time.Duration
	waitPollInterval time.Duration
}

func breakglassGet(ctx context.Context, global *GlobalOptions, id string, opts breakglassGetOpts) error {
	c, err := getClient(global)
	if err != nil {
		return err
	}
	resp, err := c.GetBreakglassRequest(ctx, id)
	if err != nil {
		return err
	}
	if opts.waitApproval {
		elapsed := time.Duration(0)
		timedOut := false
		if !breakglassApprovalWaitDone(resp) {
			pollRes, pollErr := pollBreakglassApprovalWait(ctx, c, id, approvalPollConfig{
				interval: opts.waitPollInterval,
				timeout:  opts.waitTimeout,
			})
			if pollErr != nil {
				return pollErr
			}
			resp = pollRes.req
			timedOut = pollRes.timedOut
			elapsed = pollRes.elapsed
			printBreakglassApprovalWaitOutcome(resp, timedOut, elapsed)
		}
		return finishBreakglassWait(global, resp, timedOut)
	}
	if global.OutputFormat == output.FormatJSON {
		return output.JSON(os.Stdout, resp)
	}
	renderBreakglassGetHuman(os.Stdout, resp, false)
	return nil
}

type breakglassPollConfig struct {
	interval time.Duration
	timeout  time.Duration
}

type breakglassPollResult struct {
	req      *client.BreakglassRequest
	timedOut bool
	elapsed  time.Duration
}

func isTerminalBreakglassStatus(status string) bool {
	switch status {
	case "active", "rejected", "denied", "expired":
		return true
	default:
		return false
	}
}

func finishBreakglassWait(global *GlobalOptions, req *client.BreakglassRequest, timedOut bool) error {
	if global.OutputFormat == output.FormatJSON {
		if err := renderBreakglassRequest(global, req, timedOut); err != nil {
			return err
		}
		return breakglassApprovalWaitError(req, timedOut)
	}
	renderBreakglassGetHuman(os.Stdout, req, timedOut)
	return breakglassApprovalWaitError(req, timedOut)
}

// pollBreakglassRequest polls until peer approval completes (breakglass request/get --wait-approval).
func pollBreakglassRequest(ctx context.Context, c APIClient, requestID string, cfg breakglassPollConfig) (*breakglassPollResult, error) {
	return pollBreakglassApprovalWait(ctx, c, requestID, approvalPollConfig(cfg))
}

func clearBreakglassPollLine() {
	if output.IsTerminal() {
		fmt.Fprintf(os.Stderr, "\r\033[K")
	}
}

// printBreakglassWaitOutcome prints poll result for breakglass request/get --wait-approval.
func printBreakglassWaitOutcome(req *client.BreakglassRequest, timedOut bool, elapsed time.Duration) {
	printBreakglassApprovalWaitOutcome(req, timedOut, elapsed)
}

func renderBreakglassGetHuman(w io.Writer, req *client.BreakglassRequest, timedOut bool) {
	if req == nil {
		return
	}
	deployment := breakglassApprovalDeployment()
	next := breakglassRequestNextStep(req, deployment, timedOut)

	fmt.Fprintf(w, "ID:        %s\n", req.RequestID)
	fmt.Fprintf(w, "PROFILE:   %s\n", req.Profile)
	fmt.Fprintf(w, "TARGET:    %s\n", breakglassTargetCluster(req.TargetCluster))
	fmt.Fprintf(w, "STATUS:    %s\n", breakglassLifecycleStatus(req))
	fmt.Fprintf(w, "APPROVAL:  %s\n", breakglassWorkflowApproval(req))
	fmt.Fprintf(w, "REASON:    %s\n", output.Dash(req.Reason))
	fmt.Fprintf(w, "OPERATOR:  %s\n", output.Dash(req.Operator))
	if req.ReqSessionID != "" {
		fmt.Fprintf(w, "REQ_SESSION_ID: %s\n", req.ReqSessionID)
	}
	if req.ReqSignerARN != "" {
		fmt.Fprintf(w, "REQ_SIGNER_ARN: %s\n", req.ReqSignerARN)
	}
	if req.ReqTaskID != "" {
		fmt.Fprintf(w, "REQ_TASK_ID:    %s\n", req.ReqTaskID)
	}
	if req.TargetType != "" {
		fmt.Fprintf(w, "TYPE:      %s\n", req.TargetType)
	}
	fmt.Fprintf(w, "CREATED:   %s\n", formatBreakglassTime(req.CreatedAt))
	if req.RequestExpiresAt != "" {
		fmt.Fprintf(w, "REQ_EXP:   %s\n", formatBreakglassTime(req.RequestExpiresAt))
	}
	if req.GrantExpiresAt != "" {
		fmt.Fprintf(w, "GRANT_EXP: %s\n", formatBreakglassTime(req.GrantExpiresAt))
	}
	if req.ExpiredAt != "" {
		fmt.Fprintf(w, "EXPIRED:   %s\n", formatBreakglassTime(req.ExpiredAt))
	}
	if at := breakglassReviewedAt(req); at != "" {
		fmt.Fprintf(w, "REVIEWED_AT: %s\n", formatBreakglassTime(at))
	}
	if by := breakglassReviewer(req); by != "" {
		fmt.Fprintf(w, "REVIEWER:    %s\n", by)
	}
	for i, ev := range req.ActivateEvents {
		fmt.Fprintf(w, "ACTIVATE[%d]: %s task=%s session=%s\n",
			i+1, formatBreakglassTime(ev.At), output.Dash(ev.TaskID), output.Dash(ev.SessionID))
	}
	fmt.Fprintf(w, "REVISION:  %s\n", output.Dash(req.Revision))
	if timedOut && req.Status == "pending" {
		fmt.Fprintln(w, "NOTE:     poll timed out; still pending")
	}
	if next != "" {
		fmt.Fprintf(w, "NEXT:     %s\n", next)
	}
}

func breakglassWaitApprovalError(req *client.BreakglassRequest, timedOut bool) error {
	return breakglassApprovalWaitError(req, timedOut)
}
