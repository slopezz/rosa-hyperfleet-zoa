package cli

import (
	"github.com/spf13/cobra"
)

func newActionHistoryCommand(global *GlobalOptions) *cobra.Command {
	opts := &actionListOpts{mine: false}

	cmd := &cobra.Command{
		Use:   "history [deployment]",
		Short: "Trusted Action executions across all operators",
		Long: helpListVsHistory + `

On the laptop, pass deployment for Access. Includes an OPERATOR column; optional --target filters one cluster.`,
		Example: `  zoa action history us-east-1 --approval pending
  zoa action history us-east-1 -t mc01 --since 1h
  zoa action history --action get_pods --operator slopezma --since 7d`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				opts.deployment = args[0]
			}
			return listActionExecutions(cmd.Context(), global, opts)
		},
	}
	registerActionHistoryFlags(cmd, opts, 50)
	return cmd
}
