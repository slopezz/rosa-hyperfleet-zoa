package api

import (
	"log/slog"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/config"
)

func newApprovalEngine(cfg *config.Config, s3 S3Getter, logger *slog.Logger) *approval.Engine {
	if cfg == nil {
		return &approval.Engine{Logger: logger}
	}
	return &approval.Engine{
		Settings: approval.SettingsFromConfig(cfg),
		S3:       s3,
		Logger:   logger,
	}
}
