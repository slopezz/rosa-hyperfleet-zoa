package actions

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/rds"
	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
)

func init() {
	Register(&listRDSInstances{})
	Register(&describeRDSInstance{})
	Register(&listRDSClusters{})
	Register(&describeRDSCluster{})
	Register(&rebootRDSInstance{})
}

type RDSClient interface {
	DescribeDBInstances(ctx context.Context, params *rds.DescribeDBInstancesInput, optFns ...func(*rds.Options)) (*rds.DescribeDBInstancesOutput, error)
	DescribeDBClusters(ctx context.Context, params *rds.DescribeDBClustersInput, optFns ...func(*rds.Options)) (*rds.DescribeDBClustersOutput, error)
	RebootDBInstance(ctx context.Context, params *rds.RebootDBInstanceInput, optFns ...func(*rds.Options)) (*rds.RebootDBInstanceOutput, error)
}

type listRDSInstances struct{}

func (l *listRDSInstances) Metadata() ActionMetadata {
	return ActionMetadata{
		Name:          "list_rds_instances",
		Scope:         ScopeAWS,
		Type:          TypeRead,
		ExecutionMode: ExecutionModeSync,
		Description:   "List RDS DB instances in the RC account (DescribeDBInstances summary rows + count).",
		Authorization: approval.CatalogAuthorization{
			Approval: approval.WireNone,
		},
		TargetTypes:    []string{TargetTypeRC},
		TimeoutSeconds: 60,
		Examples: []string{
			"zoa action run list_rds_instances --reason ROSAENG-1234",
		},
		Parameters: []ParameterDef{},
	}
}

func (l *listRDSInstances) Validate(_ context.Context, params *ExecutionParams) error {
	if params.AWSConfig == nil {
		return fmt.Errorf("AWS configuration is required")
	}
	return nil
}

func (l *listRDSInstances) Execute(ctx context.Context, params *ExecutionParams) (*ActionResult, error) {
	client := rds.NewFromConfig(*params.AWSConfig)
	return listDBInstances(ctx, client, params)
}

func listDBInstances(ctx context.Context, client RDSClient, params *ExecutionParams) (*ActionResult, error) {
	params.Logger.Info("listing RDS DB instances")

	var all []map[string]interface{}
	var marker *string

	for {
		out, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{
			Marker: marker,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to list RDS DB instances: %w", err)
		}
		for _, inst := range out.DBInstances {
			all = append(all, compactDBInstance(inst))
		}
		if out.Marker == nil {
			break
		}
		marker = out.Marker
	}

	return &ActionResult{
		Success: true,
		Output: map[string]interface{}{
			"instances": all,
			"count":     len(all),
		},
		Summary: fmt.Sprintf("Found %d RDS DB instances", len(all)),
	}, nil
}

type describeRDSInstance struct{}

func (d *describeRDSInstance) Metadata() ActionMetadata {
	return ActionMetadata{
		Name:          "describe_rds_instance",
		Scope:         ScopeAWS,
		Type:          TypeRead,
		ExecutionMode: ExecutionModeSync,
		Description:   "Describe an RDS or Aurora DB instance (full DescribeDBInstances object).",
		Authorization: approval.CatalogAuthorization{
			Approval: approval.WireNone,
		},
		TargetTypes:    []string{TargetTypeRC},
		TimeoutSeconds: 60,
		Examples: []string{
			"zoa action run describe_rds_instance --name mydb --reason ROSAENG-1234",
		},
		Parameters: []ParameterDef{
			{Name: "name", Required: true, Description: "RDS DBInstanceIdentifier"},
		},
	}
}

func (d *describeRDSInstance) Validate(_ context.Context, params *ExecutionParams) error {
	if params.AWSConfig == nil {
		return fmt.Errorf("AWS configuration is required")
	}
	if params.Params["name"] == "" {
		return fmt.Errorf("parameter 'name' is required")
	}
	return nil
}

func (d *describeRDSInstance) Execute(ctx context.Context, params *ExecutionParams) (*ActionResult, error) {
	client := rds.NewFromConfig(*params.AWSConfig)
	return describeDBInstance(ctx, client, params)
}

func describeDBInstance(ctx context.Context, client RDSClient, params *ExecutionParams) (*ActionResult, error) {
	name := params.Params["name"]
	params.Logger.Info("describing RDS DB instance", "name", name)

	out, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{
		DBInstanceIdentifier: &name,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to describe RDS instance %q: %w", name, err)
	}
	if len(out.DBInstances) == 0 {
		return nil, fmt.Errorf("RDS instance %q not found", name)
	}

	inst := out.DBInstances[0]
	detail, err := awsSDKToOutputMap(inst)
	if err != nil {
		return nil, fmt.Errorf("marshal RDS instance %q: %w", name, err)
	}

	return &ActionResult{
		Success: true,
		Output:  detail,
		Summary: fmt.Sprintf("RDS instance %q: status=%s, engine=%s",
			name, rdsSafeStr(inst.DBInstanceStatus), rdsSafeStr(inst.Engine)),
	}, nil
}

type listRDSClusters struct{}

func (l *listRDSClusters) Metadata() ActionMetadata {
	return ActionMetadata{
		Name:          "list_rds_clusters",
		Scope:         ScopeAWS,
		Type:          TypeRead,
		ExecutionMode: ExecutionModeSync,
		Description:   "List RDS/Aurora DB clusters in the RC account (DescribeDBClusters summary rows + count).",
		Authorization: approval.CatalogAuthorization{
			Approval: approval.WireNone,
		},
		TargetTypes:    []string{TargetTypeRC},
		TimeoutSeconds: 60,
		Examples: []string{
			"zoa action run list_rds_clusters --reason ROSAENG-1234",
		},
		Parameters: []ParameterDef{},
	}
}

func (l *listRDSClusters) Validate(_ context.Context, params *ExecutionParams) error {
	if params.AWSConfig == nil {
		return fmt.Errorf("AWS configuration is required")
	}
	return nil
}

func (l *listRDSClusters) Execute(ctx context.Context, params *ExecutionParams) (*ActionResult, error) {
	client := rds.NewFromConfig(*params.AWSConfig)
	return listDBClusters(ctx, client, params)
}

func listDBClusters(ctx context.Context, client RDSClient, params *ExecutionParams) (*ActionResult, error) {
	params.Logger.Info("listing RDS DB clusters")

	var all []map[string]interface{}
	var marker *string

	for {
		out, err := client.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{
			Marker: marker,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to list RDS DB clusters: %w", err)
		}
		for _, cluster := range out.DBClusters {
			all = append(all, compactDBCluster(cluster))
		}
		if out.Marker == nil {
			break
		}
		marker = out.Marker
	}

	return &ActionResult{
		Success: true,
		Output: map[string]interface{}{
			"clusters": all,
			"count":    len(all),
		},
		Summary: fmt.Sprintf("Found %d RDS DB clusters", len(all)),
	}, nil
}

type describeRDSCluster struct{}

func (d *describeRDSCluster) Metadata() ActionMetadata {
	return ActionMetadata{
		Name:          "describe_rds_cluster",
		Scope:         ScopeAWS,
		Type:          TypeRead,
		ExecutionMode: ExecutionModeSync,
		Description:   "Describe an RDS/Aurora DB cluster (full DescribeDBClusters object).",
		Authorization: approval.CatalogAuthorization{
			Approval: approval.WireNone,
		},
		TargetTypes:    []string{TargetTypeRC},
		TimeoutSeconds: 60,
		Examples: []string{
			"zoa action run describe_rds_cluster --name regional-seaplane-db --reason ROSAENG-1234",
		},
		Parameters: []ParameterDef{
			{Name: "name", Required: true, Description: "RDS DBClusterIdentifier"},
		},
	}
}

func (d *describeRDSCluster) Validate(_ context.Context, params *ExecutionParams) error {
	if params.AWSConfig == nil {
		return fmt.Errorf("AWS configuration is required")
	}
	if params.Params["name"] == "" {
		return fmt.Errorf("parameter 'name' is required")
	}
	return nil
}

func (d *describeRDSCluster) Execute(ctx context.Context, params *ExecutionParams) (*ActionResult, error) {
	client := rds.NewFromConfig(*params.AWSConfig)
	return describeDBCluster(ctx, client, params)
}

func describeDBCluster(ctx context.Context, client RDSClient, params *ExecutionParams) (*ActionResult, error) {
	name := params.Params["name"]
	params.Logger.Info("describing RDS DB cluster", "name", name)

	out, err := client.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{
		DBClusterIdentifier: &name,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to describe RDS cluster %q: %w", name, err)
	}
	if len(out.DBClusters) == 0 {
		return nil, fmt.Errorf("RDS cluster %q not found", name)
	}

	cluster := out.DBClusters[0]
	detail, err := awsSDKToOutputMap(cluster)
	if err != nil {
		return nil, fmt.Errorf("marshal RDS cluster %q: %w", name, err)
	}

	return &ActionResult{
		Success: true,
		Output:  detail,
		Summary: fmt.Sprintf("RDS cluster %q: status=%s, engine=%s",
			name, rdsSafeStr(cluster.Status), rdsSafeStr(cluster.Engine)),
	}, nil
}

type rebootRDSInstance struct{}

func (r *rebootRDSInstance) Metadata() ActionMetadata {
	return ActionMetadata{
		Name:          "reboot_rds_instance",
		Scope:         ScopeAWS,
		Type:          TypeWrite,
		ExecutionMode: ExecutionModeSync,
		Description:   "Reboot an RDS DB instance in the RC account (peer approval before dispatch).",
		Authorization: approval.PeerTAAuth{
			Checks: approval.Checks{
				Directory:  true,
				Title:      true,
				TitleLevel: approval.TitleLevelStrict,
				RootChain:  true,
				Country:    false,
			},
			RequestHours:  24,
			DispatchHours: 4,
		}.Catalog(),
		TargetTypes:          []string{TargetTypeRC},
		TimeoutSeconds:       120,
		WriteCooldownSeconds: 300,
		DryRunAction:         "describe_rds_instance",
		Examples: []string{
			"zoa action run reboot_rds_instance --name mydb --reason ROSAENG-1234",
			"zoa action run reboot_rds_instance --name mydb --reason ROSAENG-1234 --dry-run",
		},
		Parameters: []ParameterDef{
			{Name: "name", Required: true, Description: "RDS DBInstanceIdentifier"},
		},
	}
}

func (r *rebootRDSInstance) Validate(_ context.Context, params *ExecutionParams) error {
	if params.AWSConfig == nil {
		return fmt.Errorf("AWS configuration is required")
	}
	if params.Params["name"] == "" {
		return fmt.Errorf("parameter 'name' is required")
	}
	return nil
}

func (r *rebootRDSInstance) Execute(ctx context.Context, params *ExecutionParams) (*ActionResult, error) {
	client := rds.NewFromConfig(*params.AWSConfig)
	return rebootDBInstance(ctx, client, params)
}

func rebootDBInstance(ctx context.Context, client RDSClient, params *ExecutionParams) (*ActionResult, error) {
	name := params.Params["name"]
	params.Logger.Info("rebooting RDS DB instance", "name", name)

	requestedAt := time.Now().UTC().Format(time.RFC3339)
	out, err := client.RebootDBInstance(ctx, &rds.RebootDBInstanceInput{DBInstanceIdentifier: &name})
	if err != nil {
		return nil, fmt.Errorf("reboot RDS instance %q: %w", name, err)
	}
	status := ""
	if out.DBInstance != nil && out.DBInstance.DBInstanceStatus != nil {
		status = *out.DBInstance.DBInstanceStatus
	}
	output := MutationOutput("rds-db-instance", name, "reboot_requested", status, "", map[string]any{
		"requested_at": requestedAt,
	})
	return &ActionResult{
		Success: true,
		Output:  output,
		Summary: fmt.Sprintf("Reboot requested for RDS instance %q (status=%s)", name, status),
	}, nil
}

func compactDBInstance(inst rdstypes.DBInstance) map[string]interface{} {
	row := map[string]interface{}{
		"name":          rdsSafeStr(inst.DBInstanceIdentifier),
		"status":        rdsSafeStr(inst.DBInstanceStatus),
		"engine":        rdsSafeStr(inst.Engine),
		"engineVersion": rdsSafeStr(inst.EngineVersion),
		"instanceClass": rdsSafeStr(inst.DBInstanceClass),
		"multiAZ":       inst.MultiAZ,
	}
	if inst.DBClusterIdentifier != nil {
		row["dbClusterIdentifier"] = *inst.DBClusterIdentifier
	}
	if inst.PromotionTier != nil {
		row["promotionTier"] = *inst.PromotionTier
	}
	return row
}

func compactDBCluster(cluster rdstypes.DBCluster) map[string]interface{} {
	return map[string]interface{}{
		"name":          rdsSafeStr(cluster.DBClusterIdentifier),
		"status":        rdsSafeStr(cluster.Status),
		"engine":        rdsSafeStr(cluster.Engine),
		"engineVersion": rdsSafeStr(cluster.EngineVersion),
		"memberCount":   len(cluster.DBClusterMembers),
	}
}

func rdsSafeStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
