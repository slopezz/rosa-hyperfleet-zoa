package cli

import (
	"github.com/spf13/cobra"
)

func newBreakglassCommand(global *GlobalOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "breakglass",
		Short: "Break-glass emergency access (boundary)",
		Long: `Request, list, and activate break-glass grants from inside the boundary (ZOA_API_URL).

  zoa breakglass list / history — your requests vs fleet audit (see list/history --help)

Laptop approvers use: zoa breakglass approve <deployment>/<request-id>`,
	}
	cmd.AddCommand(
		newBreakglassCatalogCommand(global),
		newBreakglassDescribeCommand(global),
		newBreakglassRequestCommand(global),
		newBreakglassListCommand(global),
		newBreakglassHistoryCommand(global),
		newBreakglassGetCommand(global),
		newBreakglassActivateCommand(global),
		newBreakglassApproveCommand(global),
		newBreakglassRejectCommand(global),
	)
	return cmd
}

func newBreakglassApproveCommand(global *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "approve <deployment>/<request-id>",
		Short: "Approve a pending break-glass request (laptop / Access)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			global.Deployment = deploymentFromCompound(args[0])
			c, err := getClient(global)
			if err != nil {
				return err
			}
			return c.ApproveBreakglass(cmd.Context(), args[0])
		},
	}
}

func newBreakglassRejectCommand(global *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "reject <deployment>/<request-id>",
		Short: "Reject a pending break-glass request (laptop / Access)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			global.Deployment = deploymentFromCompound(args[0])
			c, err := getClient(global)
			if err != nil {
				return err
			}
			return c.RejectBreakglass(cmd.Context(), args[0])
		},
	}
}

func deploymentFromCompound(compound string) string {
	dep, _, err := ParseSessionID(compound)
	if err != nil {
		return ""
	}
	return dep
}
