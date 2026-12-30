package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/output"
)

type breakglassListOpts struct {
	deployment    string
	mine          bool
	target        string
	profile       string
	operator      string
	since         string
	until         string
	status        string
	approval      string
	reviewer      string
	reviewedSince string
	limit         int
}

func listBreakglassRequests(ctx context.Context, global *GlobalOptions, opts *breakglassListOpts) error {
	if err := resolveAccessDeployment(global, opts.deployment); err != nil {
		return err
	}
	c, err := getClient(global)
	if err != nil {
		return err
	}
	list, err := c.ListBreakglassRequests(ctx, &client.BreakglassListParams{
		Mine:          opts.mine,
		Target:        opts.target,
		Profile:       opts.profile,
		Operator:      opts.operator,
		Since:         opts.since,
		Until:         opts.until,
		Status:        opts.status,
		Approval:      opts.approval,
		Reviewer:      opts.reviewer,
		ReviewedSince: opts.reviewedSince,
		Limit:         opts.limit,
	})
	if err != nil {
		return err
	}
	return printBreakglassRequestTable(global, list, opts.mine)
}

func registerBreakglassListFlags(cmd *cobra.Command, opts *breakglassListOpts, defaultLimit int) {
	cmd.Flags().StringVarP(&opts.target, "target", "t", "", "Filter by target cluster (default: all targets in deployment)")
	cmd.Flags().StringVar(&opts.profile, "profile", "", "Filter by break-glass profile (e.g. kube_read)")
	cmd.Flags().StringVar(&opts.since, "since", "24h", "Start of time window (duration: 1h, 7d; date: 2026-08-25; RFC3339)")
	cmd.Flags().StringVar(&opts.until, "until", "", "End of time window (same formats as --since; default: now)")
	cmd.Flags().StringVar(&opts.status, "status", "", "Filter by lifecycle status (pending, active, expired, denied)")
	cmd.Flags().StringVar(&opts.approval, "approval", "", "Filter by approval outcome (pending, approved, rejected)")
	cmd.Flags().StringVar(&opts.reviewer, "reviewer", "", "Filter by peer reviewer")
	cmd.Flags().StringVar(&opts.reviewedSince, "reviewed-since", "", "Only rows reviewed on/after this time (duration or RFC3339)")
	cmd.Flags().IntVar(&opts.limit, "limit", defaultLimit, "Max results (max 200)")
}

func registerBreakglassHistoryFlags(cmd *cobra.Command, opts *breakglassListOpts, defaultLimit int) {
	registerBreakglassListFlags(cmd, opts, defaultLimit)
	cmd.Flags().StringVar(&opts.operator, "operator", "", "Filter by operator")
}

func newBreakglassListCommand(global *GlobalOptions) *cobra.Command {
	opts := &breakglassListOpts{mine: true}
	cmd := &cobra.Command{
		Use:   "list [deployment]",
		Short: "List your break-glass requests",
		Long: helpListVsHistory + `

On the laptop, pass deployment for Access; omit inside boundary (ZOA_API_URL).`,
		Example: `  zoa breakglass list us-east-1
  zoa breakglass list us-east-1 --since 7d --status pending
  zoa breakglass list -t regional -o wide`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				opts.deployment = args[0]
			}
			return listBreakglassRequests(cmd.Context(), global, opts)
		},
	}
	registerBreakglassListFlags(cmd, opts, 50)
	return cmd
}

func breakglassProgressWriter() io.Writer {
	return os.Stderr
}

func breakglassTargetCluster(cluster string) string {
	if cluster != "" {
		return cluster
	}
	if t := os.Getenv("ZOA_TARGET"); t != "" {
		return t
	}
	return "unknown"
}

func breakglassApprovalDeployment() string {
	if d := os.Getenv("ZOA_DEPLOYMENT"); d != "" {
		return d
	}
	return "<deployment>"
}

func breakglassLifecycleStatus(req *client.BreakglassRequest) string {
	if req == nil || req.Status == "" {
		return "-"
	}
	return req.Status
}

func breakglassWorkflowApproval(req *client.BreakglassRequest) string {
	if req == nil || req.Approval == "" {
		return "-"
	}
	return req.Approval
}

func breakglassReviewedAt(req *client.BreakglassRequest) string {
	if req == nil {
		return ""
	}
	return req.ReviewedAt
}

func breakglassReviewer(req *client.BreakglassRequest) string {
	if req == nil {
		return ""
	}
	return req.Reviewer
}

func breakglassReviewedSummary(req *client.BreakglassRequest) string {
	at := breakglassReviewedAt(req)
	if at == "" {
		return ""
	}
	ts := formatBreakglassTime(at)
	by := breakglassReviewer(req)
	if by != "" {
		return fmt.Sprintf("%s · %s", ts, by)
	}
	return ts
}

// formatBreakglassActivationsForTable renders activate task ids (full detail in -o json).
func formatBreakglassActivationsForTable(events []client.BreakglassActivateEvent) string {
	if len(events) == 0 {
		return output.Dash("")
	}
	if len(events) == 1 {
		tid := events[0].TaskID
		if tid == "" {
			return formatBreakglassTime(events[0].At)
		}
		return output.Truncate(tid, 28)
	}
	return strconv.Itoa(len(events)) + " activates"
}

func breakglassActivationsSummary(req *client.BreakglassRequest) string {
	if req == nil {
		return "-"
	}
	return formatBreakglassActivationsForTable(req.ActivateEvents)
}

func breakglassSessionDisplay(sessionID string, wide bool) string {
	if sessionID == "" {
		return "-"
	}
	if wide || len(sessionID) <= 12 {
		return sessionID
	}
	return sessionID[:8]
}

func breakglassSignerShort(arn string) string {
	if arn == "" {
		return "-"
	}
	if i := strings.LastIndex(arn, "/"); i >= 0 && i < len(arn)-1 {
		return arn[i+1:]
	}
	return arn
}

func breakglassValidUntil(req *client.BreakglassRequest) string {
	if req == nil {
		return ""
	}
	switch req.Status {
	case "pending":
		return req.RequestExpiresAt
	case "active":
		return req.GrantExpiresAt
	default:
		return ""
	}
}

func breakglassTimeLeftShort(until string) string {
	if until == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339Nano, until)
	if err != nil {
		t, err = time.Parse(time.RFC3339, until)
	}
	if err != nil {
		return ""
	}
	d := time.Until(t)
	if d < 0 {
		return "ended"
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Round(time.Minute)/time.Minute))
	}
	h := int((d + time.Hour - time.Nanosecond) / time.Hour)
	return fmt.Sprintf("%dh", h)
}

func printBreakglassRequestTable(global *GlobalOptions, list *client.BreakglassRequestList, mine bool) error {
	if global.OutputFormat == output.FormatJSON {
		return output.JSON(os.Stdout, list)
	}
	if list == nil || len(list.Items) == 0 {
		fmt.Fprintln(os.Stdout, "No break-glass requests found")
		return nil
	}

	wide := global.OutputFormat == output.FormatWide
	showOperator := listTableShowOperator(wide, mine)
	tw := output.NewTable(os.Stdout)

	rowHeader := "CREATED\tID\tPROFILE\tTARGET\tSTATUS\tAPPROVAL\tREQUEST_EXPIRES\tGRANT_EXPIRES\tACTIVATIONS\tREASON"
	if showOperator {
		rowHeader = "CREATED\tOPERATOR\tID\tPROFILE\tTARGET\tSTATUS\tAPPROVAL\tREQUEST_EXPIRES\tGRANT_EXPIRES\tACTIVATIONS\tREASON"
	}
	if wide {
		fmt.Fprintln(tw, rowHeader+"\tREQ_SESSION_ID\tREQ_TASK_ID\tREQ_SIGNER_ARN\tACCOUNT_ID\tEXPIRED_AT\tREVIEWED_AT\tREVIEWER")
	} else {
		fmt.Fprintln(tw, rowHeader)
	}

	for i := range list.Items {
		r := &list.Items[i]
		created := formatBreakglassTime(r.CreatedAt)
		requestID := r.RequestID
		profile := r.Profile
		target := output.Truncate(breakglassTargetCluster(r.TargetCluster), 25)
		status := breakglassLifecycleStatus(r)
		approval := breakglassWorkflowApproval(r)
		reqExp := formatBreakglassTime(r.RequestExpiresAt)
		grantExp := formatBreakglassTime(r.GrantExpiresAt)
		activations := breakglassActivationsSummary(r)
		reason := output.Truncate(output.Dash(r.Reason), 40)
		if !wide && mine {
			reason = output.Truncate(output.Dash(r.Reason), 30)
		}

		if wide {
			expiredAt := formatBreakglassTime(r.ExpiredAt)
			reviewedAt := formatBreakglassTime(breakglassReviewedAt(r))
			reviewerCol := output.Dash(breakglassReviewer(r))
			row := fmt.Sprintf("%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s",
				created, requestID, profile, target, status, approval, reqExp, grantExp, activations, reason,
			)
			if showOperator {
				row = fmt.Sprintf("%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s",
					created, output.Dash(r.Operator), requestID, profile, target, status, approval, reqExp, grantExp, activations, reason,
				)
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
				row,
				breakglassSessionDisplay(r.ReqSessionID, true),
				output.Dash(r.ReqTaskID),
				output.Truncate(breakglassSignerShort(r.ReqSignerARN), 24),
				output.Dash(r.AccountID),
				expiredAt, reviewedAt, reviewerCol,
			)
			continue
		}

		if showOperator {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
				created, output.Dash(r.Operator), requestID, profile, target, status, approval, reqExp, grantExp, activations, reason,
			)
		} else {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
				created, requestID, profile, target, status, approval, reqExp, grantExp, activations, reason,
			)
		}
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	return nil
}

func formatBreakglassTime(s string) string {
	if s == "" {
		return "-"
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC().Format("2006-01-02 15:04:05")
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC().Format("2006-01-02 15:04:05")
	}
	return output.Truncate(s, 19)
}
