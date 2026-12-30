package cli

import (
	"github.com/spf13/cobra"
)

func newActionCommand(global *GlobalOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "action",
		Short: "Trusted Actions (catalog, run, list, history, get, artifacts)",
		Long: `Trusted Actions against the target cluster behind ZOA_API_URL (boundary).

Typical flow:
  zoa action catalog
  zoa action run <action> --reason <ticket> ...
  zoa action list / history  — your executions vs fleet audit (see list/history --help)
  zoa action get <execution-id>`,
		Example: `  zoa action catalog
  zoa action describe get_resource
  zoa action run get_resource --resource pods -n kube-system --reason ROSAENG-1234
  zoa action list
  zoa action history --since 7d`,
	}
	cmd.AddCommand(
		newActionCatalogCommand(global),
		newActionDescribeCommand(global),
		newActionRunCommand(global),
		newActionListCommand(global),
		newActionHistoryCommand(global),
		newActionGetCommand(global),
		newActionOutputCommand(global),
		newActionLogsCommand(global),
		newActionDownloadCommand(global),
		newActionApproveCommand(global),
		newActionRejectCommand(global),
	)
	return cmd
}
