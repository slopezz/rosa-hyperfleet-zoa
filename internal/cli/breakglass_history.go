package cli

import (
	"github.com/spf13/cobra"
)

func newBreakglassHistoryCommand(global *GlobalOptions) *cobra.Command {
	opts := &breakglassListOpts{mine: false}
	cmd := &cobra.Command{
		Use:   "history",
		Short: "Break-glass requests across all operators",
		Long: helpListVsHistory + `

Includes an OPERATOR column in the default table. Optional --target filters one cluster.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return listBreakglassRequests(cmd.Context(), global, *opts)
		},
	}
	registerBreakglassHistoryFlags(cmd, opts, 50)
	return cmd
}
