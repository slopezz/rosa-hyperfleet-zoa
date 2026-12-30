package actions

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/aws/aws-sdk-go-v2/service/rds/types"
)

type mockRDSClient struct {
	instances []types.DBInstance
	instance  *types.DBInstance
	clusters  []types.DBCluster
	cluster   *types.DBCluster
	err       error
	rebootID  string
}

func (m *mockRDSClient) DescribeDBInstances(_ context.Context, in *rds.DescribeDBInstancesInput, _ ...func(*rds.Options)) (*rds.DescribeDBInstancesOutput, error) {
	if m.err != nil {
		return nil, m.err
	}
	if in.DBInstanceIdentifier != nil {
		if m.instance != nil && *in.DBInstanceIdentifier == aws.ToString(m.instance.DBInstanceIdentifier) {
			return &rds.DescribeDBInstancesOutput{DBInstances: []types.DBInstance{*m.instance}}, nil
		}
		return &rds.DescribeDBInstancesOutput{}, nil
	}
	return &rds.DescribeDBInstancesOutput{DBInstances: m.instances}, nil
}

func (m *mockRDSClient) DescribeDBClusters(_ context.Context, in *rds.DescribeDBClustersInput, _ ...func(*rds.Options)) (*rds.DescribeDBClustersOutput, error) {
	if m.err != nil {
		return nil, m.err
	}
	if in.DBClusterIdentifier != nil {
		if m.cluster != nil && *in.DBClusterIdentifier == aws.ToString(m.cluster.DBClusterIdentifier) {
			return &rds.DescribeDBClustersOutput{DBClusters: []types.DBCluster{*m.cluster}}, nil
		}
		return &rds.DescribeDBClustersOutput{}, nil
	}
	return &rds.DescribeDBClustersOutput{DBClusters: m.clusters}, nil
}

func (m *mockRDSClient) RebootDBInstance(_ context.Context, params *rds.RebootDBInstanceInput, _ ...func(*rds.Options)) (*rds.RebootDBInstanceOutput, error) {
	if m.err != nil {
		return nil, m.err
	}
	m.rebootID = *params.DBInstanceIdentifier
	status := "rebooting"
	return &rds.RebootDBInstanceOutput{
		DBInstance: &types.DBInstance{DBInstanceStatus: &status},
	}, nil
}

func rdsTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
}

func TestListRDSInstances_WhenInstancesExist_ItShouldReturnList(t *testing.T) {
	mock := &mockRDSClient{
		instances: []types.DBInstance{
			{
				DBInstanceIdentifier: aws.String("db-a"),
				DBInstanceStatus:     aws.String("available"),
				Engine:               aws.String("postgres"),
			},
			{
				DBInstanceIdentifier: aws.String("db-b"),
				DBInstanceStatus:     aws.String("available"),
				Engine:               aws.String("postgres"),
			},
		},
	}
	params := &ExecutionParams{Params: map[string]string{}, Logger: rdsTestLogger()}

	result, err := listDBInstances(context.Background(), mock, params)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	out := result.Output.(map[string]interface{})
	if out["count"] != 2 {
		t.Errorf("count=%v want 2", out["count"])
	}
}

func TestListRDSInstances_WhenAPIFails_ItShouldReturnError(t *testing.T) {
	params := &ExecutionParams{Params: map[string]string{}, Logger: rdsTestLogger()}
	_, err := listDBInstances(context.Background(), &mockRDSClient{err: errors.New("denied")}, params)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestDescribeRDSInstance_WhenInstanceExists_ItShouldReturnFullSDKObject(t *testing.T) {
	mock := &mockRDSClient{
		instance: &types.DBInstance{
			DBInstanceIdentifier: aws.String("mydb"),
			DBInstanceArn:        aws.String("arn:aws:rds:us-east-1:123:db:mydb"),
			DBInstanceStatus:     aws.String("available"),
			Engine:               aws.String("aurora-postgresql"),
			EngineVersion:        aws.String("16.13"),
			DBInstanceClass:      aws.String("db.r6g.large"),
			StorageEncrypted:     aws.Bool(true),
		},
	}
	params := &ExecutionParams{
		Params: map[string]string{"name": "mydb"},
		Logger: rdsTestLogger(),
	}
	result, err := describeDBInstance(context.Background(), mock, params)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	out := result.Output.(map[string]interface{})
	if awsOutputString(out, "dbInstanceIdentifier", "DBInstanceIdentifier") != "mydb" {
		t.Fatalf("output=%v", out)
	}
	if out["storageEncrypted"] != true && out["StorageEncrypted"] != true {
		t.Fatalf("expected storageEncrypted in full object, got %v", out)
	}
}

func TestDescribeRDSInstance_WhenNotFound_ItShouldReturnError(t *testing.T) {
	params := &ExecutionParams{
		Params: map[string]string{"name": "missing"},
		Logger: rdsTestLogger(),
	}
	_, err := describeDBInstance(context.Background(), &mockRDSClient{}, params)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestListRDSClusters_WhenClustersExist_ItShouldReturnList(t *testing.T) {
	mock := &mockRDSClient{
		clusters: []types.DBCluster{
			{
				DBClusterIdentifier: aws.String("c1"),
				Status:              aws.String("available"),
				Engine:              aws.String("aurora-postgresql"),
				DBClusterMembers: []types.DBClusterMember{
					{DBInstanceIdentifier: aws.String("c1-writer")},
				},
			},
		},
	}
	params := &ExecutionParams{Params: map[string]string{}, Logger: rdsTestLogger()}
	result, err := listDBClusters(context.Background(), mock, params)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	out := result.Output.(map[string]interface{})
	if out["count"] != 1 {
		t.Errorf("count=%v want 1", out["count"])
	}
}

func TestDescribeRDSCluster_WhenClusterExists_ItShouldReturnFullSDKObject(t *testing.T) {
	mock := &mockRDSClient{
		cluster: &types.DBCluster{
			DBClusterIdentifier: aws.String("regional-seaplane-db"),
			Status:              aws.String("available"),
			Engine:              aws.String("aurora-postgresql"),
			EngineVersion:       aws.String("16.13"),
		},
	}
	params := &ExecutionParams{
		Params: map[string]string{"name": "regional-seaplane-db"},
		Logger: rdsTestLogger(),
	}
	result, err := describeDBCluster(context.Background(), mock, params)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	out := result.Output.(map[string]interface{})
	if awsOutputString(out, "dbClusterIdentifier", "DBClusterIdentifier") != "regional-seaplane-db" {
		t.Fatalf("output=%v", out)
	}
}

func TestRebootRDSInstance_Metadata_WhenRegistered_ItShouldRequirePeerApproval(t *testing.T) {
	meta := (&rebootRDSInstance{}).Metadata()
	if meta.Authorization.RequestHours != 24 || meta.Authorization.DispatchHours != 4 {
		t.Fatalf("hours: request=%d dispatch=%d", meta.Authorization.RequestHours, meta.Authorization.DispatchHours)
	}
	if string(meta.Authorization.Approval) == "" || string(meta.Authorization.Approval) == `"none"` {
		t.Fatalf("expected peer approval object, got %s", meta.Authorization.Approval)
	}
	if meta.DryRunAction != "describe_rds_instance" {
		t.Fatalf("dry run action=%q want describe_rds_instance", meta.DryRunAction)
	}
}

func TestRebootDBInstance_WhenAPIFails_ItShouldReturnError(t *testing.T) {
	params := &ExecutionParams{
		Params: map[string]string{"name": "mydb"},
		Logger: rdsTestLogger(),
	}
	_, err := rebootDBInstance(context.Background(), &mockRDSClient{err: errors.New("boom")}, params)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestRebootDBInstance_WhenSuccess_ItShouldReturnStatus(t *testing.T) {
	mock := &mockRDSClient{}
	params := &ExecutionParams{
		Params: map[string]string{"name": "mydb"},
		Logger: rdsTestLogger(),
	}
	res, err := rebootDBInstance(context.Background(), mock, params)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.rebootID != "mydb" {
		t.Fatalf("rebootID=%q", mock.rebootID)
	}
	out := res.Output.(map[string]any)
	if out["kind"] != "rds-db-instance" || out["name"] != "mydb" {
		t.Fatalf("output=%v", out)
	}
	if out["action"] != "reboot_requested" || out["status"] != "rebooting" {
		t.Fatalf("action/status=%v/%v", out["action"], out["status"])
	}
	if out["requested_at"] == "" {
		t.Fatal("expected requested_at")
	}
}

func TestRebootDBInstance_WhenSuccess_ItShouldSetSummary(t *testing.T) {
	params := &ExecutionParams{
		Params: map[string]string{"name": "prod-db"},
		Logger: rdsTestLogger(),
	}
	res, err := rebootDBInstance(context.Background(), &mockRDSClient{}, params)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("Reboot requested for RDS instance %q (status=rebooting)", "prod-db")
	if res.Summary != want {
		t.Fatalf("summary=%q want %q", res.Summary, want)
	}
}
