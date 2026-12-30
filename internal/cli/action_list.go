package cli

import (
	"context"
	"fmt"
	"net/url"
	"os"

	"github.com/spf13/cobra"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/output"
)

func newActionListCommand(global *GlobalOptions) *cobra.Command {
	opts := &actionListOpts{mine: true}

	cmd := &cobra.Command{
		Use:   "list [deployment]",
		Short: "List your Trusted Action executions",
		Long: helpListVsHistory + `

On the laptop, pass deployment (from zoa deployments) to reach Access; omit inside boundary (ZOA_API_URL).`,
		Example: `  zoa action list us-east-1
  zoa action list us-east-1 --since 7d --status failed
  zoa action list -t regional -o wide`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				opts.deployment = args[0]
			}
			return listActionExecutions(cmd.Context(), global, opts)
		},
	}
	registerActionListFlags(cmd, opts, 50)
	return cmd
}

// actionListOpts query filters for zoa action list and history.
type actionListOpts struct {
	deployment    string
	mine          bool
	target        string
	status        string
	approval      string
	reviewer      string
	action        string
	operator      string
	scope         string
	actionType    string
	executionMode string
	dryRun        bool
	force         bool
	since         string
	until         string
	limit         int
}

func registerActionListFlags(cmd *cobra.Command, opts *actionListOpts, defaultLimit int) {
	cmd.Flags().StringVarP(&opts.target, "target", "t", "", "Filter by target cluster")
	cmd.Flags().StringVar(&opts.status, "status", "", "Filter by status")
	cmd.Flags().StringVar(&opts.approval, "approval", "", "Filter by approval workflow (none|pending|approved|rejected)")
	cmd.Flags().StringVar(&opts.reviewer, "reviewer", "", "Filter by reviewer uid")
	cmd.Flags().StringVar(&opts.action, "action", "", "Filter by action name")
	cmd.Flags().StringVar(&opts.scope, "scope", "", "Filter by credential scope (kube|aws)")
	cmd.Flags().StringVar(&opts.actionType, "type", "", "Filter by type (read|write)")
	cmd.Flags().StringVar(&opts.executionMode, "execution-mode", "", "Filter by execution class (sync|async)")
	cmd.Flags().BoolVar(&opts.dryRun, "dry-run", false, "Show only dry-run executions")
	cmd.Flags().BoolVar(&opts.force, "force", false, "Show only forced executions")
	cmd.Flags().StringVar(&opts.since, "since", "24h", "Start of time window (duration: 1h, 7d; date: 2026-08-25; RFC3339: 2026-08-25T14:00:00Z)")
	cmd.Flags().StringVar(&opts.until, "until", "", "End of time window (same formats as --since; default: now)")
	cmd.Flags().IntVar(&opts.limit, "limit", defaultLimit, "Max results (max 200)")
}

func registerActionHistoryFlags(cmd *cobra.Command, opts *actionListOpts, defaultLimit int) {
	registerActionListFlags(cmd, opts, defaultLimit)
	cmd.Flags().StringVar(&opts.operator, "operator", "", "Filter by operator")
}

func actionListQuery(opts *actionListOpts) url.Values {
	query := url.Values{}
	if opts.mine {
		query.Set("mine", "true")
	}
	if opts.target != "" {
		query.Set("target", opts.target)
	}
	if opts.status != "" {
		query.Set("status", opts.status)
	}
	if opts.approval != "" {
		query.Set("approval", opts.approval)
	}
	if opts.reviewer != "" {
		query.Set("reviewer", opts.reviewer)
	}
	if opts.action != "" {
		query.Set("action", opts.action)
	}
	if opts.operator != "" {
		query.Set("operator", opts.operator)
	}
	if opts.scope != "" {
		query.Set("scope", opts.scope)
	}
	if opts.actionType != "" {
		query.Set("type", opts.actionType)
	}
	if opts.executionMode != "" {
		query.Set("execution_mode", opts.executionMode)
	}
	if opts.dryRun {
		query.Set("dry_run", "true")
	}
	if opts.force {
		query.Set("force", "true")
	}
	if opts.since != "" {
		query.Set("since", opts.since)
	}
	if opts.until != "" {
		query.Set("until", opts.until)
	}
	if opts.limit > 0 {
		query.Set("limit", fmt.Sprintf("%d", opts.limit))
	}
	return query
}

func listActionExecutions(ctx context.Context, global *GlobalOptions, opts *actionListOpts) error {
	if err := resolveAccessDeployment(global, opts.deployment); err != nil {
		return err
	}
	c, err := getClient(global)
	if err != nil {
		return err
	}

	query := actionListQuery(opts)
	list, err := c.ListExecutions(ctx, query)
	if err != nil {
		return err
	}

	if global.OutputFormat == output.FormatJSON {
		return output.JSON(os.Stdout, list)
	}

	if len(list.Items) == 0 {
		fmt.Fprintln(os.Stderr, "No executions found")
		return nil
	}

	wide := global.OutputFormat == output.FormatWide

	type row struct {
		created, operator, signerARN, sessionID, id, action, params, target string
		scope, typ, status, approval, reviewer, reviewedAt, rev, class      string
		reasonStr, total, outBytes                                          string
		dispatchedAt, completedAt, logBytes                                 string
	}

	rows := make([]row, 0, len(list.Items))
	maxAction, maxParams, maxTarget, maxReason, maxOperator := 6, 6, 6, 4, 8

	for _, e := range list.Items {
		actionStr := e.Action
		if e.DryRun {
			if e.RequestedAction != "" {
				actionStr += " [DRY←" + e.RequestedAction + "]"
			} else {
				actionStr += " [DRY]"
			}
		}
		if e.Force {
			actionStr += " [FORCED]"
		}
		params := formatParams(e.Params)

		if len(actionStr) > maxAction {
			maxAction = len(actionStr)
		}
		if len(params) > maxParams {
			maxParams = len(params)
		}
		if len(e.TargetCluster) > maxTarget {
			maxTarget = len(e.TargetCluster)
		}
		if len(e.Reason) > maxReason {
			maxReason = len(e.Reason)
		}
		operatorLabel := listIdentityLabel(e.Operator)
		reviewerLabel := listIdentityLabel(e.Reviewer)
		if len(operatorLabel) > maxOperator {
			maxOperator = len(operatorLabel)
		}

		rev := output.Dash(e.Revision)
		if len(rev) > 7 && rev != "-" {
			rev = rev[:7]
		}

		rows = append(rows, row{
			created:      output.FormatTimestamp(e.CreatedAt),
			operator:     operatorLabel,
			signerARN:    e.SignerARN,
			sessionID:    e.SessionID,
			id:           e.ID,
			action:       actionStr,
			params:       params,
			target:       e.TargetCluster,
			scope:        e.Scope,
			typ:          output.Dash(e.Type),
			status:       e.Status,
			approval:     executionWorkflowApproval(e.Approval),
			reviewer:     reviewerLabel,
			reviewedAt:   formatBreakglassTime(e.ReviewedAt),
			rev:          rev,
			class:        output.Dash(e.ExecutionMode),
			reasonStr:    output.Dash(e.Reason),
			total:        output.FormatDuration(e.DurationMs),
			outBytes:     output.FormatBytes(e.OutputBytes),
			dispatchedAt: output.FormatTimestamp(e.DispatchedAt),
			completedAt:  output.FormatTimestamp(e.CompletedAt),
			logBytes:     output.FormatBytes(e.LogBytes),
		})
	}

	showOperator := listTableShowOperator(wide, opts.mine)

	if wide {
		tw := output.NewTable(os.Stdout)
		fmt.Fprintln(tw, "CREATED_AT\tOPERATOR\tSIGNER_ARN\tSESSION_ID\tID\tACTION\tPARAMS\tTARGET\tSCOPE\tTYPE\tSTATUS\tAPPROVAL\tREVIEWER\tREVIEWED_AT\tREV\tMODE\tREASON\tDUR\tOUT\tDISPATCHED_AT\tCOMPLETED_AT\tLOGS")
		for _, r := range rows {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
				r.created,
				r.operator,
				r.signerARN,
				output.Dash(r.sessionID),
				r.id,
				r.action,
				output.Truncate(r.params, 70),
				r.target,
				r.scope,
				r.typ,
				r.status,
				r.approval,
				r.reviewer,
				r.reviewedAt,
				r.rev,
				r.class,
				r.reasonStr,
				r.total,
				r.outBytes,
				r.dispatchedAt,
				r.completedAt,
				r.logBytes,
			)
		}
		return tw.Flush()
	}

	if maxAction > 30 {
		maxAction = 30
	}
	if maxParams > 50 {
		maxParams = 50
	}
	if maxTarget > 25 {
		maxTarget = 25
	}
	if maxReason > 15 {
		maxReason = 15
	}
	if maxOperator > 24 {
		maxOperator = 24
	}

	if showOperator {
		fmtStr := fmt.Sprintf("%%-19s  %%-%ds  %%-36s  %%-%ds  %%-%ds  %%-%ds  %%-9s  %%-6s  %%-10s  %%-9s  %%-12s  %%-19s  %%-7s  %%-6s  %%-%ds  %%-6s  %%s\n",
			maxOperator, maxAction, maxParams, maxTarget, maxReason)
		fmt.Fprintf(os.Stdout, fmtStr,
			"CREATED_AT", "OPERATOR", "ID", "ACTION", "PARAMS", "TARGET", "SCOPE", "TYPE", "STATUS", "APPROVAL", "REVIEWER", "REVIEWED_AT", "REV", "MODE", "REASON", "DUR", "OUT")
		for _, r := range rows {
			fmt.Fprintf(os.Stdout, fmtStr,
				r.created,
				r.operator,
				r.id,
				output.Truncate(r.action, maxAction),
				output.Truncate(r.params, maxParams),
				output.Truncate(r.target, maxTarget),
				r.scope,
				r.typ,
				r.status,
				r.approval,
				r.reviewer,
				r.reviewedAt,
				r.rev,
				r.class,
				output.Truncate(r.reasonStr, maxReason),
				r.total,
				r.outBytes,
			)
		}
		return nil
	}

	fmtStr := fmt.Sprintf("%%-19s  %%-36s  %%-%ds  %%-%ds  %%-%ds  %%-9s  %%-6s  %%-10s  %%-9s  %%-12s  %%-19s  %%-7s  %%-6s  %%-%ds  %%-6s  %%s\n",
		maxAction, maxParams, maxTarget, maxReason)
	fmt.Fprintf(os.Stdout, fmtStr,
		"CREATED_AT", "ID", "ACTION", "PARAMS", "TARGET", "SCOPE", "TYPE", "STATUS", "APPROVAL", "REVIEWER", "REVIEWED_AT", "REV", "MODE", "REASON", "DUR", "OUT")
	for _, r := range rows {
		fmt.Fprintf(os.Stdout, fmtStr,
			r.created,
			r.id,
			output.Truncate(r.action, maxAction),
			output.Truncate(r.params, maxParams),
			output.Truncate(r.target, maxTarget),
			r.scope,
			r.typ,
			r.status,
			r.approval,
			r.reviewer,
			r.reviewedAt,
			r.rev,
			r.class,
			output.Truncate(r.reasonStr, maxReason),
			r.total,
			r.outBytes,
		)
	}

	return nil
}

// listIdentityLabel renders operator/reviewer in TA list tables. Boundary sessions usually
// persist a human uid; temporary direct API calls from a laptop use ResolveIdentity on the
// STS session name, but resolution failures store the full signer ARN — ShortOperator
// collapses assumed-role ARNs for readable columns (signer_arn stays full in -o wide/json).
func listIdentityLabel(s string) string {
	if s == "" {
		return "-"
	}
	return output.ShortOperator(s)
}

func formatParams(params map[string]string) string {
	if len(params) == 0 {
		return "-"
	}
	parts := make([]string, 0, len(params))
	for k, v := range params {
		parts = append(parts, k+"="+v)
	}
	return fmt.Sprintf("%v", parts)
}
