package breakglass

import "github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"

var (
	testAuthAssociate24Grant4 = approval.PeerBGAuth{
		Checks: approval.Checks{
			Directory:  true,
			Title:      true,
			TitleLevel: approval.TitleLevelDefault,
			RootChain:  true,
			Country:    false,
		},
		RequestHours: 24,
		GrantHours:   4,
	}.Catalog()
	testAuthPrincipal8Grant1 = approval.PeerBGAuth{
		Checks: approval.Checks{
			Directory:  true,
			Title:      true,
			TitleLevel: approval.TitleLevelStrict,
			RootChain:  true,
			Country:    false,
		},
		RequestHours: 8,
		GrantHours:   1,
	}.Catalog()
)
