package cli

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/cli/parambind"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/output"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
)

func newActionGetCommand(global *GlobalOptions) *cobra.Command {
	var includeOutput, includeLogs, includeAll, wait, waitApproval bool
	var waitTimeout, waitPollInterval time.Duration

	cmd := &cobra.Command{
		Use:   "get <execution-id>",
		Short: "Get execution details",
		Long:  `Get execution metadata (stdout). Use --wait-approval while peer review is pending; use --wait to poll execution completion (async reconnect).`,
		Example: `  # Get execution status and metadata
  zoa action get fa65418c-f4eb-4f5c-8314-baaeb695ba7d

  # Wait for peer approval after zoa action run <action> (peer-gated create)
  zoa action get fa65418c-f4eb-4f5c-8314-baaeb695ba7d --wait-approval

  # Include the TA output
  zoa action get fa65418c-f4eb-4f5c-8314-baaeb695ba7d --include-output

  # Wait for a running execution to finish, then show output
  zoa action get fa65418c-f4eb-4f5c-8314-baaeb695ba7d --wait --include-output

  # Reconnect after a dropped connection
  zoa action get fa65418c-f4eb-4f5c-8314-baaeb695ba7d --wait --wait-timeout 3m --include-all

  # JSON output for scripting
  zoa action get fa65418c-f4eb-4f5c-8314-baaeb695ba7d -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if includeAll {
				includeOutput = true
				includeLogs = true
			}
			return getExecution(cmd.Context(), global, args[0], getOpts{
				includeOutput:    includeOutput,
				includeLogs:      includeLogs,
				wait:             wait,
				waitApproval:     waitApproval,
				waitTimeout:      waitTimeout,
				waitPollInterval: waitPollInterval,
			})
		},
	}

	cmd.Flags().BoolVar(&includeOutput, "include-output", false, "Include execution output")
	cmd.Flags().BoolVar(&includeLogs, "include-logs", false, "Include execution logs")
	cmd.Flags().BoolVar(&includeAll, "include-all", false, "Include output + logs")
	cmd.Flags().BoolVar(&waitApproval, "wait-approval", false, parambind.GetFlagHelp("wait-approval"))
	cmd.Flags().BoolVar(&wait, "wait", false, parambind.GetFlagHelp("wait"))
	cmd.Flags().DurationVar(&waitTimeout, "wait-timeout", 5*time.Minute, parambind.GetFlagHelp("wait-timeout"))
	cmd.Flags().DurationVar(&waitPollInterval, "wait-poll-interval", 30*time.Second, parambind.GetFlagHelp("wait-poll-interval"))

	return cmd
}

type getOpts struct {
	includeOutput    bool
	includeLogs      bool
	wait             bool
	waitApproval     bool
	waitTimeout      time.Duration
	waitPollInterval time.Duration
}

func getExecution(ctx context.Context, global *GlobalOptions, id string, opts getOpts) error {
	c, err := getClient(global)
	if err != nil {
		return err
	}

	exec, err := c.GetExecution(ctx, id, "")
	if err != nil {
		return err
	}

	if opts.waitApproval {
		timedOut := false
		if !executionApprovalWaitDone(exec) {
			res, pollErr := pollExecutionApprovalWait(ctx, c, id, approvalPollConfig{
				interval: opts.waitPollInterval,
				timeout:  opts.waitTimeout,
			})
			if pollErr != nil {
				return pollErr
			}
			exec = res.exec
			timedOut = res.timedOut
			printExecutionApprovalWaitOutcome(exec, timedOut, res.elapsed)
		}
		if err := finishExecutionApprovalWaitDisplay(global, exec, timedOut); err != nil {
			return err
		}
		if global.OutputFormat != output.FormatJSON {
			if err := renderExecution(global, exec, getOpts{}); err != nil {
				return err
			}
		}
		return executionApprovalWaitError(exec, timedOut)
	}

	if opts.wait {
		if executionInApprovalPhase(exec) {
			return fmt.Errorf("execution %s still in approval phase; use --wait-approval", id)
		}
		if !isTerminalStatus(exec.Status) {
			result, pollErr := poll(ctx, c, id, pollConfig{
				interval: opts.waitPollInterval,
				timeout:  opts.waitTimeout,
			})
			if pollErr != nil {
				return pollErr
			}
			exec = result
		}
	}

	include := ""
	if opts.includeOutput && opts.includeLogs {
		include = "output,logs"
	} else if opts.includeOutput {
		include = "output"
	} else if opts.includeLogs {
		include = "logs"
	}
	if include != "" && isTerminalStatus(exec.Status) {
		full, fullErr := c.GetExecution(ctx, id, include)
		if fullErr == nil {
			exec = full
		}
	}

	// Auto-download if server returned a hint instead of actual output
	if opts.includeOutput && hasDownloadableArtifact(exec) {
		outPath, nbytes, err := autoDownloadOutput(ctx, c, id)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Auto-download failed: %v (use 'zoa action download %s' manually)\n", err, id)
		} else {
			exec.Output = "" // Clear hint so renderExecution doesn't print it
			printSavedArtifact("output", nbytes, outPath)
		}
	}

	return renderExecution(global, exec, opts)
}

// hasDownloadableArtifact returns true when the execution produced a binary
// artifact (tar.gz) that must be retrieved via 'zoa action download' instead of
// being displayed inline.
func hasDownloadableArtifact(exec *client.Execution) bool {
	return exec.OutputFormat == "tar.gz"
}

func renderExecution(global *GlobalOptions, exec *client.Execution, opts getOpts) error {
	if global.OutputFormat == output.FormatJSON {
		return output.JSON(os.Stdout, exec)
	}

	fmt.Printf("ID:        %s\n", exec.ID)
	fmt.Printf("ACTION:    %s\n", exec.Action)
	if exec.RequestedAction != "" {
		fmt.Printf("REQUESTED: %s\n", exec.RequestedAction)
	}
	fmt.Printf("TARGET:    %s\n", exec.TargetCluster)
	fmt.Printf("STATUS:    %s\n", exec.Status)
	if exec.Approval != "" && exec.Approval != approval.WorkflowNone {
		fmt.Printf("APPROVAL:  %s\n", executionWorkflowApproval(exec.Approval))
	}
	if exec.RequestExpiresAt != "" {
		fmt.Printf("REQ_EXP:   %s\n", formatBreakglassTime(exec.RequestExpiresAt))
	}
	if exec.DispatchExpiresAt != "" {
		fmt.Printf("DISP_EXP:  %s\n", formatBreakglassTime(exec.DispatchExpiresAt))
	}
	fmt.Printf("MODE:      %s\n", output.Dash(exec.ExecutionMode))
	fmt.Printf("DRY-RUN:   %s\n", output.FormatBool(exec.DryRun))
	fmt.Printf("FORCE:     %s\n", output.FormatBool(exec.Force))
	fmt.Printf("REASON:    %s\n", output.Dash(exec.Reason))
	fmt.Printf("OPERATOR:   %s\n", exec.Operator)
	if exec.SignerARN != "" {
		fmt.Printf("SIGNER_ARN: %s\n", exec.SignerARN)
	}
	if exec.SessionID != "" {
		fmt.Printf("SESSION_ID: %s\n", exec.SessionID)
	}
	fmt.Printf("REVISION:   %s\n", output.Dash(exec.Revision))
	if len(exec.Params) > 0 {
		parts := make([]string, 0, len(exec.Params))
		for k, v := range exec.Params {
			parts = append(parts, k+"="+v)
		}
		fmt.Printf("PARAMS:    %s\n", strings.Join(parts, " "))
	} else {
		fmt.Printf("PARAMS:    -\n")
	}
	fmt.Printf("CREATED:   %s\n", output.FormatTimestamp(exec.CreatedAt))
	fmt.Printf("COMPLETED: %s\n", output.FormatTimestamp(exec.CompletedAt))
	fmt.Printf("DURATION:  %s\n", output.FormatDuration(exec.DurationMs))

	if opts.includeOutput && exec.Output.String() != "" {
		fmt.Println("---")
		output.PrintTAOutput(os.Stdout, exec.Output.String())
	}
	if opts.includeLogs && exec.Logs != "" {
		fmt.Println("---")
		fmt.Print(exec.Logs)
	}

	return nil
}
