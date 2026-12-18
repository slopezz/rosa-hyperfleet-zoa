package cli

import (
	"github.com/spf13/cobra"
)

func newActionHistoryCommand(global *GlobalOptions) *cobra.Command {
	opts := &actionListOpts{mine: false}

	cmd := &cobra.Command{
		Use:   "history",
		Short: "Trusted Action executions across all operators",
		Long: helpListVsHistory + `

Includes an OPERATOR column in the default table. Optional --target filters one cluster.`,
		Example: `  zoa action history
  zoa action history -t mc01 --since 1h
  zoa action history --action get_pods --operator slopezma --since 7d
  zoa action history -o json`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return listActionExecutions(cmd.Context(), global, opts)
		},
	}
	registerActionHistoryFlags(cmd, opts, 20)
	return cmd
}
