package handler

import (
	"github.com/aws/aws-lambda-go/events"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/config"
)

// mockConfig wraps a real config.Config to inject test values without env vars.
type mockConfig struct {
	mode string
}

func (m *mockConfig) toConfig() *config.Config {
	return &config.Config{
		HandlerMode:               m.mode,
		TargetCluster:             "test-cluster",
		ReconcilerDeadlineSeconds: 55,
		ExecutionDeadlineSeconds:  295,
	}
}

func newMockHTTPEvent(method, path, query string) *events.APIGatewayV2HTTPRequest {
	return &events.APIGatewayV2HTTPRequest{
		RawPath:        path,
		RawQueryString: query,
		RequestContext: events.APIGatewayV2HTTPRequestContext{
			HTTP: events.APIGatewayV2HTTPRequestContextHTTPDescription{
				Method: method,
				Path:   path,
			},
		},
		Headers: map[string]string{},
	}
}
