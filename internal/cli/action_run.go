package cli

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/cli/parambind"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/cli/reason"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/output"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
)

type runOptions struct {
	ta            parambind.RunTAParams
	reason        string
	force         bool
	dryRun        bool
	noWait        bool
	wait          bool
	waitApproval  bool
	waitTimeout   time.Duration
	pollInterval  time.Duration
	timeout       time.Duration
	executionMode string
	params        []string
}

func newActionRunCommand(global *GlobalOptions) *cobra.Command {
	opts := &runOptions{}

	cmd := &cobra.Command{
		Use:   "run <action> [flags]",
		Short: "Execute a Trusted Action",
		Long: `Dispatch a Trusted Action against a target cluster and wait for completion.

The target cluster is determined by the Lambda endpoint (ZOA_API_URL). Each Lambda
serves exactly one EKS cluster — set ZOA_API_URL to point at the right one.

The result (stdout of the TA script) is printed to stdout on success.
On failure, logs are printed to stderr. Use --no-wait to fire and forget.`,
		Example: `  # Basic read action
  zoa action run get_resource --resource pods -n cert-manager --reason ROSAENG-1234

  # All namespaces with verbose JSON, piped to jq
  zoa action run get_resource --resource pods -A -v --reason ROSAENG-1234 | jq '.[] | select(.status != "Running")'

  # Write action
  zoa action run rollout_restart --resource deployment -n cert-manager --name cert-manager-webhook --reason ROSAENG-1234

  # Write action with force (bypass cooldown and concurrency limits)
  zoa action run rollout_restart --resource deployment -n cert-manager --name cert-manager-webhook --reason ROSAENG-1234 --force

  # Dry run (executes the dry_run_action variant, no side effects)
  zoa action run delete_pod -n cert-manager --name cert-manager-webhook-abc123 --reason ROSAENG-1234 --dry-run

  # Destructive action
  zoa action run delete_pod -n cert-manager --name cert-manager-webhook-abc123 --reason ROSAENG-1234

  # Fire and forget (don't wait for completion)
  zoa action run get_resource --resource nodes --reason ROSAENG-1234 --no-wait -o json`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return fmt.Errorf("missing action name\n\n  Usage: zoa action run <action> --reason <ticket>\n  Run 'zoa action catalog' to see available actions")
			}
			if len(args) > 1 {
				return fmt.Errorf("unexpected argument %q — action parameters must be passed as flags\n\n  Example: zoa action run %s --resource %s --reason <ticket>\n  Run 'zoa action describe %s' to see available parameters",
					args[1], args[0], args[1], args[0])
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAction(cmd.Context(), global, opts, args[0])
		},
	}

	parambind.RegisterTAParamFlags(cmd, &opts.ta)
	cmd.Flags().StringVar(&opts.reason, "reason", "", parambind.RunFlagHelp("reason"))
	cmd.Flags().BoolVar(&opts.force, "force", false, parambind.RunFlagHelp("force"))
	cmd.Flags().BoolVar(&opts.dryRun, "dry-run", false, parambind.RunFlagHelp("dry-run"))
	cmd.Flags().BoolVar(&opts.noWait, "no-wait", false, parambind.RunFlagHelp("no-wait"))
	cmd.Flags().BoolVar(&opts.waitApproval, "wait-approval", false, parambind.RunFlagHelp("wait-approval"))
	cmd.Flags().BoolVar(&opts.wait, "wait", false, parambind.RunFlagHelp("wait"))
	cmd.Flags().DurationVar(&opts.waitTimeout, "wait-timeout", 5*time.Minute, "Max poll duration when --wait-approval or --wait is active")
	cmd.Flags().DurationVar(&opts.pollInterval, "wait-poll-interval", 30*time.Second, "Poll frequency when --wait-approval or --wait is active")
	cmd.Flags().DurationVar(&opts.timeout, "timeout", 0, parambind.RunFlagHelp("timeout"))
	cmd.Flags().StringVar(&opts.executionMode, "execution-mode", "", parambind.RunFlagHelp("execution-mode"))
	cmd.Flags().StringArrayVar(&opts.params, "param", nil, parambind.RunFlagHelp("param"))

	cmd.ValidArgsFunction = func(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) == 0 {
			return completeActionCatalogNames(toComplete), cobra.ShellCompDirectiveNoFileComp
		}
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	_ = cmd.RegisterFlagCompletionFunc("param", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		action := ""
		if len(args) > 0 {
			action = args[0]
		}
		if action == "" {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return actionParameterCompletions(action, toComplete), cobra.ShellCompDirectiveNoSpace
	})

	return cmd
}

func runAction(ctx context.Context, global *GlobalOptions, opts *runOptions, action string) error {
	c, err := getClient(global)
	if err != nil {
		return err
	}

	if isExecutionUUID(action) {
		resp, err := c.DispatchExecution(ctx, action, &client.DispatchRequest{
			Force: opts.force,
		})
		if err != nil {
			return fmt.Errorf("dispatch failed: %w", err)
		}
		return finishRunAfterDispatch(ctx, global, opts, c, action, resp)
	}

	reasonValue, err := reason.Resolve(opts.reason)
	if err != nil {
		return err
	}

	params := parambind.ToAPIParams(opts.ta, opts.params)

	req := &client.DispatchRequest{
		Reason:         reasonValue,
		Params:         params,
		Force:          opts.force,
		DryRun:         opts.dryRun,
		ExecutionMode:  opts.executionMode,
		TimeoutSeconds: int(opts.timeout.Seconds()),
	}

	resp, err := c.Dispatch(ctx, action, req)
	if err != nil {
		return fmt.Errorf("dispatch failed: %w", err)
	}
	return finishRunAfterDispatch(ctx, global, opts, c, action, resp)
}

func finishRunAfterDispatch(ctx context.Context, global *GlobalOptions, opts *runOptions, c APIClient, action string, resp *client.DispatchResponse) error {
	tags := formatTags(action, resp.Action, opts.force, opts.dryRun)

	isAsync := resp.ExecutionMode == "async"
	fireAndForget := opts.noWait || (isAsync && !opts.wait)

	if fireAndForget {
		if global.OutputFormat == output.FormatJSON {
			return output.JSON(os.Stdout, resp)
		}
		fmt.Fprintf(os.Stderr, "✓ %s [%s]%s\n", resp.ID, resp.TargetCluster, tags)
		if isAsync {
			fmt.Fprintf(os.Stderr, "  dispatched (async) — use 'zoa action get %s' or --wait to track\n", resp.ID)
		}
		return nil
	}

	fmt.Fprintf(os.Stderr, "✓ %s [%s]%s\n", resp.ID, resp.TargetCluster, tags)

	if isTerminalStatus(resp.Status) {
		if resp.Output.String() != "" || resp.Logs != "" {
			exec := &client.Execution{
				ID:              resp.ID,
				Action:          resp.Action,
				RequestedAction: resp.RequestedAction,
				TargetCluster:   resp.TargetCluster,
				Operator:        resp.Operator,
				SessionID:       resp.SessionID,
				Status:          resp.Status,
				ExecutionMode:   resp.ExecutionMode,
				Scope:           resp.Scope,
				Type:            resp.Type,
				DryRun:          resp.DryRun,
				Force:           resp.Force,
				DurationMs:      resp.DurationMs,
				Output:          resp.Output,
				Logs:            resp.Logs,
			}
			return printRunResult(ctx, global, exec)
		}
		include := "output"
		if resp.Status != "succeeded" {
			include = "logs"
		}
		full, err := c.GetExecution(ctx, resp.ID, include)
		if err != nil {
			full = &client.Execution{ID: resp.ID, Status: resp.Status}
		}
		return printRunResult(ctx, global, full)
	}

	if isAwaitingPeerApproval(resp) {
		if opts.waitApproval {
			return waitExecutionApprovalAfterCreate(ctx, global, c, resp.ID, approvalPollConfig{
				interval: opts.pollInterval,
				timeout:  opts.waitTimeout,
			})
		}
		return printPeerApprovalPendingResult(global, resp)
	}

	if !isAsync {
		return fmt.Errorf("unexpected non-terminal status %q from sync execution %s (server bug)", resp.Status, resp.ID)
	}

	result, err := poll(ctx, c, resp.ID, pollConfig{
		interval: opts.pollInterval,
		timeout:  opts.waitTimeout,
	})
	if err != nil {
		return err
	}

	return printRunResult(ctx, global, result)
}

func isAwaitingPeerApproval(resp *client.DispatchResponse) bool {
	if resp == nil {
		return false
	}
	if resp.Status != "pending" {
		return false
	}
	approvalState := resp.Approval
	if approvalState == "" && resp.ApprovalRequired {
		approvalState = approval.WorkflowPending
	}
	return approvalState == approval.WorkflowPending
}

func printPeerApprovalPendingResult(global *GlobalOptions, resp *client.DispatchResponse) error {
	if global.OutputFormat == output.FormatJSON {
		return output.JSON(os.Stdout, resp)
	}
	printPeerApprovalCreateResult(os.Stderr, resp)
	return nil
}

func isTerminalStatus(status string) bool {
	switch status {
	case "succeeded", "failed", "timed_out", "rejected", "expired":
		return true
	}
	return false
}

func waitExecutionApprovalAfterCreate(ctx context.Context, global *GlobalOptions, c APIClient, executionID string, cfg approvalPollConfig) error {
	exec, err := c.GetExecution(ctx, executionID, "")
	if err != nil {
		return err
	}
	timedOut := false
	elapsed := time.Duration(0)
	if !executionApprovalWaitDone(exec) {
		res, pollErr := pollExecutionApprovalWait(ctx, c, executionID, cfg)
		if pollErr != nil {
			return pollErr
		}
		exec = res.exec
		timedOut = res.timedOut
		elapsed = res.elapsed
		printExecutionApprovalWaitOutcome(exec, timedOut, elapsed)
	}
	if err := finishExecutionApprovalWaitDisplay(global, exec, timedOut); err != nil {
		return err
	}
	return executionApprovalWaitError(exec, timedOut)
}

type pollConfig struct {
	interval time.Duration
	timeout  time.Duration
}

func poll(ctx context.Context, c APIClient, id string, cfg pollConfig) (*client.Execution, error) {
	start := time.Now()

	for {
		exec, err := c.GetExecution(ctx, id, "")
		if err != nil {
			return nil, fmt.Errorf("polling execution: %w", err)
		}

		if isTerminalStatus(exec.Status) {
			fmt.Fprintf(os.Stderr, "\r\033[K")
			include := "output"
			if exec.Status != "succeeded" {
				include = "logs"
			}
			full, err := c.GetExecution(ctx, id, include)
			if err == nil {
				if full.OutputBytes == nil && exec.OutputBytes != nil {
					full.OutputBytes = exec.OutputBytes
				}
				return full, nil
			}
			return exec, nil
		}

		elapsed := time.Since(start)
		if elapsed >= cfg.timeout {
			fmt.Fprintf(os.Stderr, "\r\033[K")
			return exec, fmt.Errorf("timed out after %s (status: %s)", elapsed.Round(time.Second), exec.Status)
		}

		if output.IsTerminal() {
			fmt.Fprintf(os.Stderr, "\r\033[K⠋ %s (%s)", exec.Status, elapsed.Round(time.Second))
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(cfg.interval):
		}
	}
}

func printRunResult(ctx context.Context, global *GlobalOptions, exec *client.Execution) error {
	timing := fmt.Sprintf("%s · mode=%s", output.FormatDuration(exec.DurationMs), exec.ExecutionMode)

	if exec.Status == "succeeded" {
		fmt.Fprintf(os.Stderr, "✓ %s\n", timing)

		if global.OutputFormat == output.FormatJSON {
			return output.JSON(os.Stdout, exec)
		}
		if hasDownloadableArtifact(exec) {
			c, err := getClient(global)
			if err != nil {
				return err
			}
			outPath, nbytes, err := autoDownloadOutput(ctx, c, exec.ID)
			if err != nil {
				return fmt.Errorf("auto-download failed: %w (use 'zoa action download %s' manually)", err, exec.ID)
			}
			printSavedArtifact("output", nbytes, outPath)
			return nil
		}
		if exec.Output.String() != "" {
			fmt.Fprintf(os.Stderr, "---\n")
		}
		output.PrintTAOutput(os.Stdout, exec.Output.String())
		return nil
	}

	// Failed execution — print logs (standard ZOA behavior) and save partial output if any.
	fmt.Fprintf(os.Stderr, "✗ %s · %s\n", exec.Status, timing)
	if exec.Logs != "" {
		fmt.Fprint(os.Stderr, exec.Logs)
	}
	trySavePartialOutput(ctx, global, exec)
	return fmt.Errorf("execution %s: %s", exec.ID, exec.Status)
}

func trySavePartialOutput(ctx context.Context, global *GlobalOptions, exec *client.Execution) {
	if exec.OutputBytes == nil || *exec.OutputBytes == 0 {
		return
	}
	c, err := getClient(global)
	if err != nil {
		return
	}
	outPath, nbytes, err := autoDownloadOutput(ctx, c, exec.ID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Partial output available (%s) but download failed: %v\n  use: zoa action download %s\n",
			output.FormatBytes(exec.OutputBytes), err, exec.ID)
		return
	}
	printSavedArtifact("partial output", nbytes, outPath)
}

func formatTags(action, executedAction string, force, dryRun bool) string {
	var parts []string
	if dryRun && executedAction != "" {
		parts = append(parts, fmt.Sprintf("dry-run:%s→%s", action, executedAction))
	}
	if force {
		parts = append(parts, "forced")
	}
	if len(parts) == 0 {
		return ""
	}
	return " [" + strings.Join(parts, ", ") + "]"
}
