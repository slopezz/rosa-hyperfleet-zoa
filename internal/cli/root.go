package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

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

	// Deployment selects Central SSM /zoa/deployments/<name> for laptop Access.
	// Set via --deployment, ZOA_DEPLOYMENT_NAME, session/targets positional args,
	// or parsed from compound ids on approve/reject.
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
	global := &GlobalOptions{}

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

Laptop — peer approve or list/history without a boundary session ([deployment] or ZOA_DEPLOYMENT_NAME):
  zoa action history us-east-1 --approval pending
  zoa action approve us-east-1/<execution-id>

Discovery and session commands resolve the Access Lambda from the deployment name,
assume the invoker role, and call the Access API. ECS Exec uses scoped credentials
from Access on join (not deployment-admin roles). Requires session-manager-plugin.

All requests use your default AWS credential chain (SigV4).`,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			applyAPIURLFromEnv(global)
			applyDeploymentFromEnv(global)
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
			if cmd.Parent() != nil && accessListCommandName(cmd.Parent().Name(), name) {
				return nil
			}
			if err := requireAPIOrAccessDeployment(global); err != nil {
				return err
			}
			return nil
		},
	}

	cmd.PersistentFlags().StringVar(&global.APIURL, "api-url", "", "API Lambda URL for Trusted Actions (env: ZOA_API_URL); not used for session/discovery")
	cmd.PersistentFlags().StringVar(&global.Deployment, "deployment", "", "Deployment name for laptop Access (env: ZOA_DEPLOYMENT_NAME); list with zoa deployments")
	cmd.PersistentFlags().StringVar(&global.Region, "region", os.Getenv("AWS_REGION"), "AWS region override for custom CNAME endpoints (env: AWS_REGION)")
	cmd.PersistentFlags().StringVar(&global.DeploymentsRegion, "deployments-region", "", "Pin Central SSM region for /zoa/deployments; empty = try us-east-1 then eu-west-1 on error (deployments, targets, session)")
	cmd.PersistentFlags().StringVar(&global.AccessFunctionURL, "access-url", "", "Access Lambda URL; with --invoker-role-arn skips Central deployment SSM autodiscovery (targets and session only)")
	cmd.PersistentFlags().StringVar(&global.AccessInvokerRoleARN, "invoker-role-arn", "", "Access invoker role ARN; with --access-url skips Central deployment SSM autodiscovery (targets and session only)")
	var outputFlag string
	cmd.PersistentFlags().StringVarP(&outputFlag, "output", "o", "table", "Output format: table, wide, json")
	cobra.OnInitialize(func() {
		global.OutputFormat = output.ParseFormat(outputFlag)
	})

	cmd.AddGroup(
		&cobra.Group{ID: cmdGroupDiscovery, Title: "Discovery:"},
		&cobra.Group{ID: cmdGroupBoundary, Title: "Boundary access:"},
		&cobra.Group{ID: cmdGroupBreakglass, Title: "Break-glass:"},
		&cobra.Group{ID: cmdGroupTA, Title: "Trusted Actions:"},
		&cobra.Group{ID: cmdGroupAudit, Title: "Audit:"},
		&cobra.Group{ID: cmdGroupOther, Title: "Other:"},
	)

	deploymentsCmd := newDeploymentsCommand(global)
	deploymentsCmd.GroupID = cmdGroupDiscovery

	targetsCmd := newTargetsCommand(global)
	targetsCmd.GroupID = cmdGroupDiscovery

	sessionCmd := newSessionCommand(global)
	sessionCmd.GroupID = cmdGroupBoundary

	breakglassCmd := newBreakglassCommand(global)
	breakglassCmd.GroupID = cmdGroupBreakglass

	actionCmd := newActionCommand(global)
	actionCmd.GroupID = cmdGroupTA

	auditCmd := newAuditCommand(global)
	auditCmd.GroupID = cmdGroupAudit

	versionCmd := newVersionCommand(global)
	versionCmd.GroupID = cmdGroupOther

	completionCmd := newCompletionCommand()
	completionCmd.GroupID = cmdGroupOther

	cmd.AddCommand(
		deploymentsCmd,
		targetsCmd,
		sessionCmd,
		breakglassCmd,
		actionCmd,
		auditCmd,
		versionCmd,
		completionCmd,
	)

	return cmd
}

// applyAPIURLFromEnv sets global.APIURL from ZOA_API_URL when --api-url was not passed.
func applyAPIURLFromEnv(global *GlobalOptions) {
	if global.APIURL == "" {
		global.APIURL = os.Getenv("ZOA_API_URL")
	}
}

func applyDeploymentFromEnv(global *GlobalOptions) {
	if global.Deployment != "" {
		return
	}
	if d := os.Getenv("ZOA_DEPLOYMENT_NAME"); d != "" {
		global.Deployment = strings.TrimSpace(d)
	}
}

// requireAPIOrAccessDeployment ensures boundary commands have ZOA_API_URL and laptop
// Access commands have a deployment (or direct Access URL override on supported cmds).
func requireAPIOrAccessDeployment(global *GlobalOptions) error {
	if global.APIURL != "" {
		return nil
	}
	if global.Deployment != "" {
		return nil
	}
	if accessclient.DirectAccessOverrideActive(global.AccessFunctionURL, global.AccessInvokerRoleARN) {
		return nil
	}
	return fmt.Errorf(`no API endpoint configured

  Inside a boundary session:
    export ZOA_API_URL="https://<id>.lambda-url.<region>.on.aws"

  From the laptop (Access Lambda):
    zoa ... --deployment <name>     # names from: zoa deployments
    export ZOA_DEPLOYMENT_NAME=<name>`)
}

func getClient(global *GlobalOptions) (APIClient, error) {
	if global.ClientFactory != nil {
		return global.ClientFactory(global)
	}
	// ZOA_API_URL: regional API Lambda. Long-term: boundary-only (see awsboundary.go).
	// Temporary: CI TA e2e may call direct with profiles via loadCallerAPIAWSConfig.
	if global.APIURL != "" {
		return newRealClient(global)
	}
	// Otherwise, auto-resolve from the deployment SSM entry: read the Access URL
	// and invoker role, assume the role transparently, and create the client.
	if global.Deployment != "" {
		return newDeploymentClient(global)
	}
	return nil, fmt.Errorf("no API endpoint: set ZOA_API_URL (boundary) or --deployment / ZOA_DEPLOYMENT_NAME (laptop Access)")
}

// newRealClient: explicit API Function URL. Credential split in loadAPIAWSConfigForRealClient
// (boundary task role = target; caller profiles = temporary for direct TA e2e from CI).
func newRealClient(global *GlobalOptions) (*client.Client, error) {
	ctx := context.Background()
	cfg, err := loadAPIAWSConfigForRealClient(ctx, global.Region)
	if err != nil {
		return nil, fmt.Errorf("loading AWS config: %w", err)
	}

	stsClient := sts.NewFromConfig(cfg)
	identity, err := stsClient.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return nil, fmt.Errorf("getting caller identity: %w", err)
	}

	return client.New(global.APIURL, cfg.Credentials, client.Options{
		AccountID: *identity.Account,
		Operator:  *identity.Arn,
		Region:    global.Region,
	})
}

// newDeploymentClient auto-resolves the Access URL and invoker role from SSM,
// assumes the invoker role transparently (preserving the SRE's identity as the
// session name), and creates a client pointing at the Access Lambda.
func newDeploymentClient(global *GlobalOptions) (*client.Client, error) {
	ctx := context.Background()

	if accessclient.DirectAccessOverrideActive(global.AccessFunctionURL, global.AccessInvokerRoleARN) {
		fmt.Fprintln(os.Stderr, "warning: skipping deployment SSM autodiscovery (direct Access flags set)")
	}

	info, err := accessclient.ResolveDeployment(ctx, global.Deployment, global.DeploymentsRegion, global.AccessFunctionURL, global.AccessInvokerRoleARN)
	if err != nil {
		return nil, fmt.Errorf("resolving deployment %q: %w", global.Deployment, err)
	}

	region := global.Region
	if region == "" {
		region = info.Region
	}

	operatorARN := info.OperatorARN
	if operatorARN == "" {
		return nil, fmt.Errorf("deployment %q: missing operator ARN after invoker assume", global.Deployment)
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
