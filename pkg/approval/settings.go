package approval

import (
	"strings"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/config"
)

// Settings holds deployment-tier gates passed from Lambda env.
type Settings struct {
	AllowSelfApproval bool
	E2EOperatorUIDs   map[string]struct{}

	EnforceReviewerDirectory bool
	EnforceReviewerRootChain bool
	EnforceReviewerTitle     bool
	EnforceReviewerCountry   bool

	RootApproverUIDs     map[string]struct{}
	DirectoryBucket      string
	DirectoryKey         string
	Environment          string
	TitleMinLevelDefault string
	TitleMinLevelStrict  string
	RequiredCountry      string
}

// SettingsFromConfig builds policy settings from loaded Lambda config.
func SettingsFromConfig(cfg *config.Config) Settings {
	if cfg == nil {
		return Settings{}
	}
	return Settings{
		AllowSelfApproval:        cfg.ApprovalAllowSelfApproval,
		E2EOperatorUIDs:          uidSet(cfg.ApprovalE2EOperatorUIDs),
		EnforceReviewerDirectory: cfg.ApprovalEnforceReviewerDirectory,
		EnforceReviewerRootChain: cfg.ApprovalEnforceReviewerRootChain,
		EnforceReviewerTitle:     cfg.ApprovalEnforceReviewerTitle,
		EnforceReviewerCountry:   cfg.ApprovalEnforceReviewerCountry,
		RootApproverUIDs:         uidSet(cfg.ApprovalRootApproverUIDs),
		DirectoryBucket:          cfg.ApprovalDirectoryBucket,
		DirectoryKey:             cfg.ApprovalDirectoryKey,
		Environment:              strings.TrimSpace(cfg.ZOAEnvironment),
		TitleMinLevelDefault:     cfg.ApprovalTitleMinLevelDefault,
		TitleMinLevelStrict:      cfg.ApprovalTitleMinLevelStrict,
		RequiredCountry:          strings.TrimSpace(cfg.ApprovalRequiredCountry),
	}
}

func uidSet(csv string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, p := range strings.Split(csv, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out[p] = struct{}{}
		}
	}
	return out
}
