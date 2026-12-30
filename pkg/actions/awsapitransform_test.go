package actions

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	ekstypes "github.com/aws/aws-sdk-go-v2/service/eks/types"
	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"
)

func TestAwsSDKToOutputMap_WhenEKSCluster_ItShouldExposeIdentifierFields(t *testing.T) {
	m, err := awsSDKToOutputMap(&ekstypes.Cluster{
		Name:   aws.String("my-cluster"),
		Status: ekstypes.ClusterStatusActive,
	})
	if err != nil {
		t.Fatal(err)
	}
	if m["name"] != "my-cluster" && m["Name"] != "my-cluster" {
		t.Fatalf("name field missing: %v", m)
	}
}

func TestAwsSDKToOutputMap_WhenVPCEndpoint_ItShouldExposeID(t *testing.T) {
	m, err := awsSDKToOutputMap(ec2types.VpcEndpoint{VpcEndpointId: aws.String("vpce-abc")})
	if err != nil {
		t.Fatal(err)
	}
	if m["vpcEndpointId"] != "vpce-abc" && m["VpcEndpointId"] != "vpce-abc" {
		t.Fatalf("vpcEndpointId missing: %v", m)
	}
}

func TestAwsSDKToOutputMap_WhenRDSInstance_ItShouldExposeIdentifier(t *testing.T) {
	m, err := awsSDKToOutputMap(rdstypes.DBInstance{DBInstanceIdentifier: aws.String("mydb")})
	if err != nil {
		t.Fatal(err)
	}
	if m["dbInstanceIdentifier"] != "mydb" && m["DBInstanceIdentifier"] != "mydb" {
		t.Fatalf("dbInstanceIdentifier missing: %v", m)
	}
}

func TestAwsSDKToOutputMap_WhenRDSCluster_ItShouldExposeIdentifier(t *testing.T) {
	m, err := awsSDKToOutputMap(rdstypes.DBCluster{DBClusterIdentifier: aws.String("c1")})
	if err != nil {
		t.Fatal(err)
	}
	if m["dbClusterIdentifier"] != "c1" && m["DBClusterIdentifier"] != "c1" {
		t.Fatalf("dbClusterIdentifier missing: %v", m)
	}
}
