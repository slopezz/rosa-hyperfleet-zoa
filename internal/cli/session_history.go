package cli

import (
	"github.com/spf13/cobra"
)

func newSessionHistoryCommand(global *GlobalOptions) *cobra.Command {
	opts := &sessionListOpts{}

	cmd := &cobra.Command{
		Use:   "history <deployment>",
		Short: "View session history across all operators",
		Long: helpListVsHistory + `

Defaults to last 24 hours.`,
		Example: `  zoa session history us-east-1

  zoa session history us-east-1 --since 7d

  zoa session history us-east-1 --operator slopezma --since 7d

  zoa session history us-east-1 --status terminated --since 7d

  zoa session history us-east-1 -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.deployment = args[0]
			return listSessions(cmd.Context(), global, *opts)
		},
	}

	registerSessionHistoryFlags(cmd, opts, 50)
	return cmd
}
