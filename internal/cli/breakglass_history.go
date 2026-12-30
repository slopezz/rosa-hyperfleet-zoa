package cli

import (
	"github.com/spf13/cobra"
)

func newBreakglassHistoryCommand(global *GlobalOptions) *cobra.Command {
	opts := &breakglassListOpts{mine: false}
	cmd := &cobra.Command{
		Use:   "history [deployment]",
		Short: "Break-glass requests across all operators",
		Long: helpListVsHistory + `

On the laptop, pass deployment for Access. Includes an OPERATOR column; optional --target filters one cluster.`,
		Example: `  zoa breakglass history us-east-1 --approval pending
  zoa breakglass history us-east-1 --since 7d --status pending
  zoa breakglass history --operator slopezma --since 7d`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				opts.deployment = args[0]
			}
			return listBreakglassRequests(cmd.Context(), global, opts)
		},
	}
	registerBreakglassHistoryFlags(cmd, opts, 50)
	return cmd
}
