package api

import (
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/config"
)

func newApprovalEngine(cfg *config.Config, s3 S3Getter) *approval.Engine {
	if cfg == nil {
		return &approval.Engine{}
	}
	return &approval.Engine{
		Settings: approval.SettingsFromConfig(cfg),
		S3:       s3,
	}
}
