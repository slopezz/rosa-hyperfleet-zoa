package breakglass

import (
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/actions"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
)

func init() {
	register(&Definition{
		Metadata: ProfileMetadata{
			Name:        "aws_write",
			Scope:       ScopeAWS,
			Type:        TypeWrite,
			Description: "ReadOnlyAccess plus EC2 start/stop/reboot on RC and MC; RDS/ElastiCache reboot on RC only.",
			Authorization: approval.PeerBGAuth{
				Checks: approval.Checks{
					Directory:  true,
					Title:      true,
					TitleLevel: approval.TitleLevelDefault,
					RootChain:  true,
					Country:    false,
				},
				RequestHours: 24,
				GrantHours:   4,
			}.Catalog(),
			Capabilities: []string{
				"Includes ReadOnlyAccess (aws_read)",
				"EC2 start/stop/reboot on RC and MC",
				"RC only: RDS ApplyPendingMaintenanceAction, RebootDBInstance; ElastiCache RebootCacheCluster",
			},
			Restrictions: []string{
				"No elevated actions (EC2 terminate, PowerUser); use aws_elevated",
			},
			IAMComposition: []string{
				"Role: {cluster_id}-zoa-bg-aws-write",
			},
			TargetTypes: []string{actions.TargetTypeRC, actions.TargetTypeMC},
			Examples: []string{
				"zoa breakglass request aws_write --reason ROSAENG-1234",
				"zoa breakglass request aws_write --reason ROSAENG-1234 --wait-approval",
				"zoa breakglass request aws_write --reason ROSAENG-1234 --wait-approval --wait-timeout 10m --wait-poll-interval 1m",
			},
		},
	})
}
