package cli

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/cli/actioncatalog"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/cli/catalogauth"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/output"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/catalog"
)

func newActionCatalogCommand(global *GlobalOptions) *cobra.Command {
	catalogOpts := &catalogOptions{}
	var scopeFilter, typeFilter string

	cmd := &cobra.Command{
		Use:   "catalog",
		Short: "List available Trusted Actions",
		Long: `List Trusted Actions from the API (or --offline from this CLI build).

By default, commands call the ZOA API (requires ZOA_API_URL). Use --offline to read the
action registry embedded in this CLI build, filtered by --target-type or ` + "`" + targettypeEnvInHelp() + "`" + ` (rc or mc, same as TYPE in zoa targets).

Offline output includes a notice on stderr; the live API is the source of truth when connected.`,
		Example: `  zoa action catalog
  zoa action catalog --offline --target-type rc
  zoa action catalog -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return listActionCatalog(cmd.Context(), global, catalogOpts, scopeFilter, typeFilter)
		},
	}
	registerCatalogFlags(cmd, catalogOpts)
	registerCatalogFilterFlags(cmd, &scopeFilter, &typeFilter)
	return cmd
}

func targettypeEnvInHelp() string {
	return "ZOA_TARGET_TYPE"
}

func useActionCatalogOffline(global *GlobalOptions, catalogOpts *catalogOptions) bool {
	return catalogOpts.offline || global.APIURL == ""
}

func listActionCatalog(ctx context.Context, global *GlobalOptions, catalogOpts *catalogOptions, scopeFilter, typeFilter string) error {
	if global.OutputFormat == output.FormatMarkdown && !useActionCatalogOffline(global, catalogOpts) {
		return fmt.Errorf("-o markdown requires --offline (embedded catalog from this CLI build)")
	}
	if useActionCatalogOffline(global, catalogOpts) {
		return listActionCatalogOffline(global, catalogOpts, scopeFilter, typeFilter)
	}
	return listActionCatalogOnline(ctx, global, scopeFilter, typeFilter)
}

func listActionCatalogOnline(ctx context.Context, global *GlobalOptions, scopeFilter, typeFilter string) error {
	c, err := getClient(global)
	if err != nil {
		return err
	}

	q := catalogFilterQuery(scopeFilter, typeFilter)
	list, err := c.ListActions(ctx, q)
	if err != nil {
		return err
	}

	if global.OutputFormat == output.FormatJSON {
		return output.JSON(os.Stdout, list)
	}

	tw := output.NewTable(os.Stdout)
	writeTACatalogTable(tw, list.Items)
	return tw.Flush()
}

func listActionCatalogOffline(global *GlobalOptions, catalogOpts *catalogOptions, scopeFilter, typeFilter string) error {
	printOfflineActionCatalogNotice()
	targetType, err := resolveCatalogTargetType(catalogOpts)
	if err != nil {
		return err
	}
	if global.OutputFormat == output.FormatMarkdown {
		body, err := actioncatalog.Markdown(targetType)
		if err != nil {
			return err
		}
		fmt.Fprint(os.Stdout, body)
		return nil
	}

	items, err := actioncatalog.List(targetType)
	if err != nil {
		return err
	}
	filtered := items[:0]
	for _, a := range items {
		if !catalog.MatchCredentialScope(a.Scope, scopeFilter) {
			continue
		}
		if !catalog.MatchPrivilegeType(a.Type, typeFilter) {
			continue
		}
		filtered = append(filtered, a)
	}
	items = filtered

	if global.OutputFormat == output.FormatJSON {
		return output.JSON(os.Stdout, map[string]any{"items": items})
	}

	tw := output.NewTable(os.Stdout)
	writeTACatalogTable(tw, items)
	return tw.Flush()
}

func writeTACatalogTable(tw io.Writer, items []client.Action) {
	fmt.Fprintf(tw, "NAME\tSCOPE\tTYPE\tMODE\tAPPROVAL\tREQUEST_TTL\tDISPATCH_TTL\tDESCRIPTION\n")
	for i := range items {
		a := &items[i]
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			a.Name, a.Scope, a.Type, output.Dash(a.ExecutionMode),
			output.Dash(catalogauth.TAApprovalColumn(a)),
			output.Dash(catalogauth.TARequestColumn(a)),
			output.Dash(catalogauth.TADispatchColumn(a)),
			a.Description)
	}
}
