package cli

import (
	"context"
	"os"

	"github.com/spf13/cobra"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/cli/actioncatalog"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/cli/parambind"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/output"
)

func newActionDescribeCommand(global *GlobalOptions) *cobra.Command {
	catalogOpts := &catalogOptions{}

	cmd := &cobra.Command{
		Use:   "describe <action>",
		Short: "Describe a Trusted Action and its parameters",
		Long: `Show Trusted Action parameters and CLI bindings.

By default, calls the ZOA API. With --offline, reads embedded registry metadata (see zoa action catalog --offline).`,
		Example: `  zoa action describe get_resource
  zoa action describe get_resource --offline --target-type rc
  zoa action describe get_resource -o json`,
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

func describeActionCatalog(ctx context.Context, global *GlobalOptions, catalogOpts *catalogOptions, name string) error {
	if global.OutputFormat == output.FormatMarkdown {
		return errMarkdownCatalogOnly("zoa action catalog --offline -o markdown")
	}
	if useActionCatalogOffline(global, catalogOpts) {
		return describeActionCatalogOffline(global, catalogOpts, name)
	}
	return describeActionCatalogOnline(ctx, global, name)
}

func describeActionCatalogOnline(ctx context.Context, global *GlobalOptions, name string) error {
	c, err := getClient(global)
	if err != nil {
		return err
	}

	action, err := c.GetAction(ctx, name)
	if err != nil {
		return err
	}

	if global.OutputFormat == output.FormatJSON {
		view := parambind.EnrichDescribe(action)
		return output.JSON(os.Stdout, view)
	}

	printDescribeHuman(action, os.Stdout)
	return nil
}

func describeActionCatalogOffline(global *GlobalOptions, catalogOpts *catalogOptions, name string) error {
	printOfflineActionCatalogNotice()
	targetType, err := resolveCatalogTargetType(catalogOpts)
	if err != nil {
		return err
	}
	action, err := actioncatalog.Get(targetType, name)
	if err != nil {
		return err
	}
	if global.OutputFormat == output.FormatJSON {
		view := parambind.EnrichDescribe(action)
		return output.JSON(os.Stdout, view)
	}
	printDescribeHuman(action, os.Stdout)
	return nil
}
