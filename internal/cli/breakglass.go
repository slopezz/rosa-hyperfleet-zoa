package cli

import (
	"os"

	"github.com/spf13/cobra"
)

func newBreakglassCommand(global *GlobalOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "breakglass",
		Short: "Break-glass emergency access (boundary)",
		Long: `Request, list, and activate break-glass grants from inside the boundary (ZOA_API_URL).

  zoa breakglass list / history — your requests vs fleet audit (see list/history --help)

Peer approve from laptop (compound id) or boundary (request uuid only):
  zoa breakglass approve <deployment>/<request-id>
  zoa breakglass approve <request-id>`,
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
		Use:   "approve <id>",
		Short: "Approve a pending break-glass request (laptop or boundary)",
		Long: `Approve a pending break-glass request.

Laptop (Access): zoa breakglass approve <deployment>/<request-id>
Boundary (API):  zoa breakglass approve <request-id>`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			preparePeerDecisionClient(global, args[0])
			c, err := getClient(global)
			if err != nil {
				return err
			}
			req, err := c.ApproveBreakglass(cmd.Context(), peerDecisionPathID(args[0]))
			if err != nil {
				return err
			}
			printBreakglassApproveResult(os.Stderr, req)
			return nil
		},
	}
}

func newBreakglassRejectCommand(global *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "reject <id>",
		Short: "Reject a pending break-glass request (laptop or boundary)",
		Long: `Reject a pending break-glass request.

Laptop (Access): zoa breakglass reject <deployment>/<request-id>
Boundary (API):  zoa breakglass reject <request-id>`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			preparePeerDecisionClient(global, args[0])
			c, err := getClient(global)
			if err != nil {
				return err
			}
			req, err := c.RejectBreakglass(cmd.Context(), peerDecisionPathID(args[0]))
			if err != nil {
				return err
			}
			printBreakglassRejectResult(os.Stderr, req)
			return nil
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
