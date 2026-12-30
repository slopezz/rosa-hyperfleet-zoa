package cli

import (
	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

func newActionApproveCommand(global *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "approve <deployment>/<execution-id>",
		Short: "Approve a pending Trusted Action execution (laptop / Access)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			global.Deployment = deploymentFromCompound(args[0])
			c, err := getClient(global)
			if err != nil {
				return err
			}
			return c.ApproveExecution(cmd.Context(), args[0])
		},
	}
}

func newActionRejectCommand(global *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "reject <deployment>/<execution-id>",
		Short: "Reject a pending Trusted Action execution (laptop / Access)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			global.Deployment = deploymentFromCompound(args[0])
			c, err := getClient(global)
			if err != nil {
				return err
			}
			return c.RejectExecution(cmd.Context(), args[0])
		},
	}
}

func isExecutionUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}
