package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/spf13/cobra"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/accessclient"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/output"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/version"
)

type GlobalOptions struct {
	APIURL       string
	Region       string
	OutputFormat output.Format

	// Central SSM region for /zoa/deployments; empty = primary then replica failover.
	DeploymentsRegion string

	// Direct Access endpoint override (flags only; both required together). Not break-glass (kube/aws).
	AccessFunctionURL    string
	AccessInvokerRoleARN string

	// Deployment is set by individual commands (targets positional arg,
	// session --deployment flag) to enable auto-resolution of the Access
	// URL and invoker role from SSM. Not a user-facing global flag.
	Deployment string

	// ClientFactory overrides client creation for testing.
	// When nil, the real AWS-authenticated client is used.
	ClientFactory func(*GlobalOptions) (APIClient, error)
}

const (
	cmdGroupDiscovery  = "discovery"
	cmdGroupBoundary   = "boundary"
	cmdGroupTA         = "trusted-actions"
	cmdGroupBreakglass = "break-glass"
	cmdGroupAudit      = "audit"
	cmdGroupOther      = "other"
)

func NewRootCommand() *cobra.Command {
	opts := &GlobalOptions{}

	// zoa-cli-phase-b: trim root Long help — drop the "(legacy: zoa action run, …)" line when compat commands go.

	cmd := &cobra.Command{
		Use:   "zoa",
		Short: "ZOA — Zero Operator Access CLI",
		Long: `ZOA (Zero Operator Access) — audited SRE operations on Seaplane clusters.

Laptop — discover and open a boundary session (Central AWS login; no ZOA_API_URL):
  zoa deployments
  zoa targets us-east-1
  zoa session start us-east-1 regional --reason ROSAENG-1234

Deployment metadata comes from Central SSM (/zoa/deployments). By default the CLI tries
us-east-1, then eu-west-1 if the first read errors. Use --deployments-region to pin one
region (disables failover). Use --access-url and --invoker-role-arn together on targets
and session only to skip Central deployment SSM autodiscovery (uncommon).

Inside the boundary — Trusted Actions (API Lambda; ZOA_API_URL is set on the task):
  zoa action catalog
  zoa action run <action> --reason ROSAENG-1234 ...
  zoa action list / history / get / output / logs / download

Discovery and session commands resolve the Access Lambda from the deployment name,
assume the invoker role, and call the Access API. ECS Exec uses scoped credentials
from Access on join (not deployment-admin roles). Requires session-manager-plugin.

All requests use your default AWS credential chain (SigV4).`,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			applyAPIURLFromEnv(opts)
			name := cmd.Name()
			if name == "version" || name == "completion" || name == "help" {
				return nil
			}
			if cmd.CalledAs() == "__complete" || cmd.CalledAs() == "__completeNoDesc" {
				return nil
			}
			if catalogCommandUsesOffline(cmd) {
				return nil
			}
			// `zoa deployments` reads SSM directly — no API URL needed.
			if name == "deployments" {
				return nil
			}
			// `zoa targets <deployment>` auto-resolves from SSM via positional arg.
			if name == "targets" {
				return nil
			}
			if name == "approve" || name == "reject" {
				return nil
			}
			// Session subcommands resolve deployment from positional args or
			// compound session IDs. Let getClient decide at call time.
			if cmd.Parent() != nil && cmd.Parent().Name() == "session" {
				return nil
			}
			if opts.APIURL == "" {
				return fmt.Errorf("ZOA_API_URL not set\n\n  export ZOA_API_URL=\"https://<id>.lambda-url.<region>.on.aws\"")
			}
			return nil
		},
	}

	cmd.PersistentFlags().StringVar(&opts.APIURL, "api-url", "", "API Lambda URL for Trusted Actions (env: ZOA_API_URL); not used for session/discovery")
	cmd.PersistentFlags().StringVar(&opts.Region, "region", os.Getenv("AWS_REGION"), "AWS region override for custom CNAME endpoints (env: AWS_REGION)")
	cmd.PersistentFlags().StringVar(&opts.DeploymentsRegion, "deployments-region", "", "Pin Central SSM region for /zoa/deployments; empty = try us-east-1 then eu-west-1 on error (deployments, targets, session)")
	cmd.PersistentFlags().StringVar(&opts.AccessFunctionURL, "access-url", "", "Access Lambda URL; with --invoker-role-arn skips Central deployment SSM autodiscovery (targets and session only)")
	cmd.PersistentFlags().StringVar(&opts.AccessInvokerRoleARN, "invoker-role-arn", "", "Access invoker role ARN; with --access-url skips Central deployment SSM autodiscovery (targets and session only)")
	var outputFlag string
	cmd.PersistentFlags().StringVarP(&outputFlag, "output", "o", "table", "Output format: table, wide, json")
	cobra.OnInitialize(func() {
		opts.OutputFormat = output.ParseFormat(outputFlag)
	})

	cmd.AddGroup(
		&cobra.Group{ID: cmdGroupDiscovery, Title: "Discovery:"},
		&cobra.Group{ID: cmdGroupBoundary, Title: "Boundary access:"},
		&cobra.Group{ID: cmdGroupBreakglass, Title: "Break-glass:"},
		&cobra.Group{ID: cmdGroupTA, Title: "Trusted Actions:"},
		&cobra.Group{ID: cmdGroupAudit, Title: "Audit:"},
		&cobra.Group{ID: cmdGroupOther, Title: "Other:"},
	)

	deploymentsCmd := newDeploymentsCommand(opts)
	deploymentsCmd.GroupID = cmdGroupDiscovery

	targetsCmd := newTargetsCommand(opts)
	targetsCmd.GroupID = cmdGroupDiscovery

	sessionCmd := newSessionCommand(opts)
	sessionCmd.GroupID = cmdGroupBoundary

	breakglassCmd := newBreakglassCommand(opts)
	breakglassCmd.GroupID = cmdGroupBreakglass

	approveCmd := newApproveCommand(opts)
	approveCmd.GroupID = cmdGroupBoundary

	rejectCmd := newRejectCommand(opts)
	rejectCmd.GroupID = cmdGroupBoundary

	actionCmd := newActionCommand(opts)
	actionCmd.GroupID = cmdGroupTA

	// zoa-cli-phase-b-remove: legacy root TA commands (see action_compat.go).
	runCmd := newRunCommand(opts)
	runCmd.GroupID = cmdGroupTA

	getCmd := newGetCommand(opts)
	getCmd.GroupID = cmdGroupTA

	outputCmd := newOutputCommand(opts)
	outputCmd.GroupID = cmdGroupTA

	logsCmd := newLogsCommand(opts)
	logsCmd.GroupID = cmdGroupTA

	downloadCmd := newDownloadCommand(opts)
	downloadCmd.GroupID = cmdGroupTA

	runsCmd := newRunsCommand(opts)
	runsCmd.GroupID = cmdGroupTA

	actionsCmd := newActionsCommand(opts)
	actionsCmd.GroupID = cmdGroupTA

	describeCmd := newDescribeCommand(opts)
	describeCmd.GroupID = cmdGroupTA
	// zoa-cli-phase-b-remove end

	auditCmd := newAuditCommand(opts)
	auditCmd.GroupID = cmdGroupAudit

	versionCmd := newVersionCommand(opts)
	versionCmd.GroupID = cmdGroupOther

	completionCmd := newCompletionCommand()
	completionCmd.GroupID = cmdGroupOther

	cmd.AddCommand(
		deploymentsCmd,
		targetsCmd,
		sessionCmd,
		breakglassCmd,
		approveCmd,
		rejectCmd,
		actionCmd,
		runCmd,      // zoa-cli-phase-b-remove
		getCmd,      // zoa-cli-phase-b-remove
		outputCmd,   // zoa-cli-phase-b-remove
		logsCmd,     // zoa-cli-phase-b-remove
		downloadCmd, // zoa-cli-phase-b-remove
		runsCmd,     // zoa-cli-phase-b-remove
		actionsCmd,  // zoa-cli-phase-b-remove
		describeCmd, // zoa-cli-phase-b-remove
		auditCmd,
		versionCmd,
		completionCmd,
	)

	return cmd
}

// applyAPIURLFromEnv sets opts.APIURL from ZOA_API_URL when --api-url was not passed.
func applyAPIURLFromEnv(opts *GlobalOptions) {
	if opts.APIURL == "" {
		opts.APIURL = os.Getenv("ZOA_API_URL")
	}
}

func getClient(opts *GlobalOptions) (APIClient, error) {
	if opts.ClientFactory != nil {
		return opts.ClientFactory(opts)
	}
	// ZOA_API_URL: regional API Lambda. Long-term: boundary-only (see awsboundary.go).
	// Temporary: CI TA e2e may call direct with profiles via loadCallerAPIAWSConfig.
	if opts.APIURL != "" {
		return newRealClient(opts)
	}
	// Otherwise, auto-resolve from the deployment SSM entry: read the Access URL
	// and invoker role, assume the role transparently, and create the client.
	if opts.Deployment != "" {
		return newDeploymentClient(opts)
	}
	return nil, fmt.Errorf("ZOA_API_URL not set and no --deployment provided")
}

// newRealClient: explicit API Function URL. Credential split in loadAPIAWSConfigForRealClient
// (boundary task role = target; caller profiles = temporary for direct TA e2e from CI).
func newRealClient(opts *GlobalOptions) (*client.Client, error) {
	ctx := context.Background()
	cfg, err := loadAPIAWSConfigForRealClient(ctx, opts.Region)
	if err != nil {
		return nil, fmt.Errorf("loading AWS config: %w", err)
	}

	stsClient := sts.NewFromConfig(cfg)
	identity, err := stsClient.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return nil, fmt.Errorf("getting caller identity: %w", err)
	}

	return client.New(opts.APIURL, cfg.Credentials, client.Options{
		AccountID: *identity.Account,
		Operator:  *identity.Arn,
		Region:    opts.Region,
	})
}

// newDeploymentClient auto-resolves the Access URL and invoker role from SSM,
// assumes the invoker role transparently (preserving the SRE's identity as the
// session name), and creates a client pointing at the Access Lambda.
func newDeploymentClient(opts *GlobalOptions) (*client.Client, error) {
	ctx := context.Background()

	if accessclient.DirectAccessOverrideActive(opts.AccessFunctionURL, opts.AccessInvokerRoleARN) {
		fmt.Fprintln(os.Stderr, "warning: skipping deployment SSM autodiscovery (direct Access flags set)")
	}

	info, err := accessclient.ResolveDeployment(ctx, opts.Deployment, opts.DeploymentsRegion, opts.AccessFunctionURL, opts.AccessInvokerRoleARN)
	if err != nil {
		return nil, fmt.Errorf("resolving deployment %q: %w", opts.Deployment, err)
	}

	region := opts.Region
	if region == "" {
		region = info.Region
	}

	operatorARN := info.OperatorARN
	if operatorARN == "" {
		return nil, fmt.Errorf("deployment %q: missing operator ARN after invoker assume", opts.Deployment)
	}

	return client.New(info.AccessURL, info.Credentials, client.Options{
		AccountID: info.AccountID,
		Operator:  operatorARN,
		Region:    region,
	})
}

func newVersionCommand(global *GlobalOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "version",
		Short: "Print client and server version information",
		RunE: func(cmd *cobra.Command, args []string) error {
			clientInfo := version.Get()

			if global.OutputFormat == output.FormatJSON {
				result := map[string]interface{}{
					"client": clientInfo,
				}
				if global.APIURL != "" {
					c, err := getClient(global)
					if err == nil {
						if sv, err := c.ServerVersion(cmd.Context()); err == nil {
							result["server"] = sv
						} else {
							result["server_error"] = err.Error()
						}
					}
				}
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(result)
			}

			fmt.Printf("Client: %s\n", clientInfo.String())

			if global.APIURL == "" {
				fmt.Println("Server: (not configured — set ZOA_API_URL)")
				return nil
			}

			c, err := getClient(global)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Server: error creating client: %v\n", err)
				return nil
			}
			sv, err := c.ServerVersion(cmd.Context())
			if err != nil {
				fmt.Fprintf(os.Stderr, "Server: unreachable (%v)\n", err)
				return nil
			}
			fmt.Printf("Server: zoa %s (commit: %s, built: %s, %s, %s)\n",
				sv.Version, sv.GitCommit, sv.BuildDate, sv.GoVersion, sv.Platform)
			fmt.Printf("Target: %s\n", sv.Target)
			return nil
		},
	}
	return cmd
}

func newCompletionCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "completion [bash|zsh|fish]",
		Short: "Generate shell completion scripts (usage: zoa completion [bash|zsh|fish])",
		Long: `Generate shell completion scripts for zoa.

To load completions:

  # bash (current session)
  source <(zoa completion bash)

  # bash (persistent — add to ~/.bashrc)
  zoa completion bash > /etc/bash_completion.d/zoa

  # zsh (current session)
  source <(zoa completion zsh)

  # zsh (persistent — place in $fpath)
  zoa completion zsh > "${fpath[1]}/_zoa"

  # fish
  zoa completion fish | source`,
		ValidArgs:             []string{"bash", "zsh", "fish"},
		DisableFlagsInUseLine: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return cmd.Help()
			}
			switch args[0] {
			case "bash":
				return cmd.Root().GenBashCompletion(os.Stdout)
			case "zsh":
				return cmd.Root().GenZshCompletion(os.Stdout)
			case "fish":
				return cmd.Root().GenFishCompletion(os.Stdout, true)
			default:
				return fmt.Errorf("unsupported shell: %s (valid: bash, zsh, fish)", args[0])
			}
		},
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if len(args) == 0 {
				return []string{"bash", "zsh", "fish"}, cobra.ShellCompDirectiveNoFileComp
			}
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
	}
	cmd.Args = cobra.MaximumNArgs(1)
	return cmd
}
