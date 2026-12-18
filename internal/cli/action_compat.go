// zoa-cli-phase-b: delete this entire file (legacy root TA commands).
// Grep repo for "zoa-cli-phase-b" for remaining wiring/docs/tests.

package cli

import (
	"strings"

	"github.com/spf13/cobra"
)

func newRunsCommand(global *GlobalOptions) *cobra.Command {
	opts := &actionListOpts{}

	cmd := &cobra.Command{
		Use:   "runs [flags]",
		Short: "List recent executions",
		Example: `  zoa runs -t mc01
  zoa runs --status failed --since 24h
  zoa runs -o json | jq '.items[] | {id, action, params, target_cluster}'`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return listActionExecutions(cmd.Context(), global, opts)
		},
	}

	registerActionListFlags(cmd, opts, 20)
	return cmd
}

func newRunCommand(global *GlobalOptions) *cobra.Command {
	return newCompatRunCommand(global)
}

func newGetCommand(global *GlobalOptions) *cobra.Command {
	return newCompatGetCommand(global)
}

func newOutputCommand(global *GlobalOptions) *cobra.Command {
	return newCompatOutputCommand(global)
}

func newLogsCommand(global *GlobalOptions) *cobra.Command {
	return newCompatLogsCommand(global)
}

func newDownloadCommand(global *GlobalOptions) *cobra.Command {
	return newCompatDownloadCommand(global)
}

func newActionsCommand(global *GlobalOptions) *cobra.Command {
	catalogOpts := &catalogOptions{}
	var scopeFilter, typeFilter string

	cmd := &cobra.Command{
		Use:     "actions [action]",
		Short:   "List available Trusted Actions",
		Aliases: []string{"catalog"},
		Long: `List or describe Trusted Actions.

By default, commands call the ZOA API (requires ZOA_API_URL). Use --offline to read the
action registry embedded in this CLI build, filtered by --target-type or ` + "`" + targettypeEnvInHelp() + "`" + ` (rc or mc, same as TYPE in zoa targets).

Offline output includes a notice on stderr; the live API is the source of truth when connected.`,
		Example: `  zoa actions
  zoa actions --offline --target-type rc
  zoa actions get_resource
  zoa actions -o json`,
		Args: cobra.MaximumNArgs(1),
		ValidArgsFunction: func(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if len(args) == 0 {
				return completeActionCatalogNames(toComplete), cobra.ShellCompDirectiveNoFileComp
			}
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				return describeActionCatalog(cmd.Context(), global, catalogOpts, args[0])
			}
			return listActionCatalog(cmd.Context(), global, catalogOpts, scopeFilter, typeFilter)
		},
	}
	registerCatalogFlags(cmd, catalogOpts)
	registerCatalogFilterFlags(cmd, &scopeFilter, &typeFilter)
	return cmd
}

func newDescribeCommand(global *GlobalOptions) *cobra.Command {
	catalogOpts := &catalogOptions{}

	cmd := &cobra.Command{
		Use:   "describe <action>",
		Short: "Show Trusted Action details",
		Long: `Show Trusted Action parameters and CLI bindings.

By default, calls the ZOA API. With --offline, reads embedded registry metadata (see zoa actions --offline).`,
		Example: `  zoa describe get_resource
  zoa describe get_resource --offline --target-type rc
  zoa describe rollout_restart -o json`,
		Args: cobra.ExactArgs(1),
		ValidArgsFunction: func(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if len(args) == 0 {
				return completeActionCatalogNames(toComplete), cobra.ShellCompDirectiveNoFileComp
			}
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return describeActionCatalog(cmd.Context(), global, catalogOpts, args[0])
		},
	}
	registerCatalogFlags(cmd, catalogOpts)
	return cmd
}

func newCompatRunCommand(global *GlobalOptions) *cobra.Command {
	cmd := newActionRunCommand(global)
	cmd.Use = "run <action> [flags]"
	patchCompatRunArgs(cmd)
	return cmd
}

func patchCompatRunArgs(cmd *cobra.Command) {
	orig := cmd.Args
	cmd.Args = func(c *cobra.Command, args []string) error {
		if len(args) == 0 {
			return orig(c, args)
		}
		err := orig(c, args)
		if err == nil {
			return nil
		}
		msg := err.Error()
		msg = strings.ReplaceAll(msg, "zoa action run", "zoa run")
		msg = strings.ReplaceAll(msg, "zoa action catalog", "zoa actions")
		msg = strings.ReplaceAll(msg, "zoa action describe", "zoa describe")
		return errCompat(msg)
	}
}

type errCompat string

func (e errCompat) Error() string { return string(e) }

func newCompatGetCommand(global *GlobalOptions) *cobra.Command {
	cmd := newActionGetCommand(global)
	cmd.Use = "get <execution-id>"
	return cmd
}

func newCompatOutputCommand(global *GlobalOptions) *cobra.Command {
	cmd := newActionOutputCommand(global)
	cmd.Use = "output <execution-id>"
	return cmd
}

func newCompatLogsCommand(global *GlobalOptions) *cobra.Command {
	cmd := newActionLogsCommand(global)
	cmd.Use = "logs <execution-id>"
	return cmd
}

func newCompatDownloadCommand(global *GlobalOptions) *cobra.Command {
	cmd := newActionDownloadCommand(global)
	cmd.Use = "download <execution-id> [flags]"
	return cmd
}
