// zoa-cli-phase-b: delete with action_compat.go.

package cli

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
)

func TestListActionExecutions_WhenRootRunsCompat_ItShouldNotSetMine(t *testing.T) {
	now := time.Now()
	dur := int64(2500)
	mock := &mockClient{
		listExecutionsFn: func(_ context.Context, query url.Values) (*client.ExecutionList, error) {
			if query.Get("mine") == "true" {
				t.Error("root runs compat must not set mine=true")
			}
			if query.Get("limit") != "20" {
				t.Errorf("expected limit=20, got %q", query.Get("limit"))
			}
			return &client.ExecutionList{
				Items: []client.Execution{{
					ID: "exec-run-1", Action: "get_pods", TargetCluster: "mc-useast1-1",
					Status: "succeeded", Scope: "kube", Type: "read", ExecutionMode: "sync",
					Operator: "arn:aws:iam::123456:user/slopezma", CreatedAt: &now, DurationMs: &dur,
					Params: map[string]string{"namespace": "grafana"},
				}},
				Count: 1,
			}, nil
		},
	}
	global := newMockGlobalOpts(mock)
	opts := &actionListOpts{limit: 20}
	if err := listActionExecutions(context.Background(), global, opts); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
