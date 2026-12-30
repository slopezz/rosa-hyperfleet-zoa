package breakglass

import (
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/actions"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
)

func init() {
	register(&Definition{
		Metadata: ProfileMetadata{
			Name:        "aws_elevated",
			Scope:       ScopeAWS,
			Type:        TypeElevated,
			Description: "PowerUserAccess with Deny guards on ZOA control-plane immutability.",
			Authorization: approval.PeerBGAuth{
				Checks: approval.Checks{
					Directory:  true,
					Title:      true,
					TitleLevel: approval.TitleLevelStrict,
					RootChain:  true,
					Country:    false,
				},
				RequestHours: 8,
				GrantHours:   1,
			}.Catalog(),
			Capabilities: []string{
				"PowerUserAccess in the session account (e.g. EC2 terminate for stuck nodes on MC)",
				"Immutability Deny: ZOA S3 artifacts, Dynamo rows/tables, ZOA Lambdas, boundary ECS Exec",
			},
			Restrictions: []string{
				"IAM/org mutation and broad secrets/KMS paths remain denied (Terraform policy sidebar)",
			},
			IAMComposition: []string{
				"Role: {cluster_id}-zoa-bg-aws-elevated",
			},
			TargetTypes: []string{actions.TargetTypeRC, actions.TargetTypeMC},
			Examples: []string{
				"zoa breakglass request aws_elevated --reason ROSAENG-1234",
				"zoa breakglass request aws_elevated --reason ROSAENG-1234 --wait-approval",
				"zoa breakglass request aws_elevated --reason ROSAENG-1234 --wait-approval --wait-timeout 10m --wait-poll-interval 1m",
			},
		},
	})
}
