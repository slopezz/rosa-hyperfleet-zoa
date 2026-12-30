package cli

import (
	"os"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

func newActionApproveCommand(global *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "approve <id>",
		Short: "Approve a pending Trusted Action execution (laptop or boundary)",
		Long: `Approve a pending Trusted Action execution.

Laptop (Access): zoa action approve <deployment>/<execution-id>
Boundary (API):  zoa action approve <execution-id>`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			preparePeerDecisionClient(global, args[0])
			c, err := getClient(global)
			if err != nil {
				return err
			}
			exec, err := c.ApproveExecution(cmd.Context(), peerDecisionPathID(args[0]))
			if err != nil {
				return err
			}
			printExecutionApproveResult(os.Stderr, exec)
			return nil
		},
	}
}

func newActionRejectCommand(global *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "reject <id>",
		Short: "Reject a pending Trusted Action execution (laptop or boundary)",
		Long: `Reject a pending Trusted Action execution.

Laptop (Access): zoa action reject <deployment>/<execution-id>
Boundary (API):  zoa action reject <execution-id>`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			preparePeerDecisionClient(global, args[0])
			c, err := getClient(global)
			if err != nil {
				return err
			}
			exec, err := c.RejectExecution(cmd.Context(), peerDecisionPathID(args[0]))
			if err != nil {
				return err
			}
			printExecutionRejectResult(os.Stderr, exec)
			return nil
		},
	}
}

func isExecutionUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}
