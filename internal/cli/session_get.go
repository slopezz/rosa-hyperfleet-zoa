package cli

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/output"
)

func newSessionGetCommand(opts *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "get <deployment/session-id>",
		Short: "Get a boundary session",
		Long: `Get one session by compound ID (deployment/session-id).

Uses the Access API (same autodiscovery as session list).`,
		Example: `  zoa session get us-east-1/1989937d-0889-485d-b64e-facee9e0150d
  zoa session get us-east-1/1989937d-0889-485d-b64e-facee9e0150d -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			deployment, rawID, err := ParseSessionID(args[0])
			if err != nil {
				return err
			}
			if opts.APIURL == "" {
				opts.Deployment = deployment
			}
			c, err := getClient(opts)
			if err != nil {
				return fmt.Errorf("creating client: %w", err)
			}
			session, err := getSessionWithCompat(cmd.Context(), c, rawID)
			if err != nil {
				return fmt.Errorf("getting session: %w", err)
			}
			compoundID := FormatSessionID(deployment, session.SessionID)
			if opts.OutputFormat == output.FormatJSON {
				return output.JSON(os.Stdout, map[string]any{
					"session_id": compoundID,
					"session":    session,
				})
			}
			renderSessionGetHuman(os.Stdout, compoundID, session)
			return nil
		},
	}
}

func renderSessionGetHuman(w io.Writer, compoundID string, s *client.Session) {
	if s == nil {
		return
	}
	fmt.Fprintf(w, "SESSION ID: %s\n", compoundID)
	fmt.Fprintf(w, "TARGET:     %s\n", s.TargetCluster)
	fmt.Fprintf(w, "STATUS:     %s\n", s.Status)
	fmt.Fprintf(w, "REASON:     %s\n", output.Dash(s.Reason))
	fmt.Fprintf(w, "OPERATOR:   %s\n", output.Dash(s.Operator))
	if s.SignerARN != "" {
		fmt.Fprintf(w, "SIGNER_ARN: %s\n", s.SignerARN)
	}
	if s.TaskID != "" {
		fmt.Fprintf(w, "TASK_ID:    %s\n", s.TaskID)
	}
	if s.Region != "" {
		fmt.Fprintf(w, "REGION:     %s\n", s.Region)
	}
	fmt.Fprintf(w, "CREATED:    %s\n", output.Dash(s.CreatedAt))
	fmt.Fprintf(w, "DEADLINE:   %s\n", output.Dash(s.Deadline))
	if s.CompletedAt != "" {
		fmt.Fprintf(w, "ENDED:      %s\n", s.CompletedAt)
	}
	if s.StopReason != "" {
		fmt.Fprintf(w, "STOP:       %s\n", s.StopReason)
	}
	if len(s.ExecSessionIDs) > 0 {
		fmt.Fprintf(w, "EXEC:       %s\n", formatExecSessionsForTable(s.ExecSessionIDs))
	}
}
