package cli

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/cli/targettype"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/output"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/actions"
)

func TestListActions_WhenActionsExist_ItShouldReturnNilError(t *testing.T) {
	mock := &mockClient{
		listActionsFn: func(_ context.Context) (*client.ActionList, error) {
			return &client.ActionList{
				Items: []client.Action{
					{Name: "get_pods", Scope: "kube", Type: "read", Description: "List pods"},
					{Name: "rollout_restart", Scope: "kube", Type: "write", Description: "Restart deployment"},
				},
			}, nil
		},
	}

	global := newMockGlobalOpts(mock)
	err := listActionCatalog(context.Background(), global, &catalogOptions{}, "", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestListActions_WhenJSONFormat_ItShouldReturnNilError(t *testing.T) {
	mock := &mockClient{
		listActionsFn: func(_ context.Context) (*client.ActionList, error) {
			return &client.ActionList{
				Items: []client.Action{
					{Name: "get_pods", Scope: "kube", Type: "read"},
				},
			}, nil
		},
	}

	global := newMockGlobalOpts(mock)
	global.OutputFormat = output.FormatJSON
	err := listActionCatalog(context.Background(), global, &catalogOptions{}, "", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestListActions_WhenClientReturnsError_ItShouldPropagateError(t *testing.T) {
	mock := &mockClient{
		listActionsFn: func(_ context.Context) (*client.ActionList, error) {
			return nil, &client.APIError{Code: "forbidden", Reason: "access denied"}
		},
	}

	global := newMockGlobalOpts(mock)
	err := listActionCatalog(context.Background(), global, &catalogOptions{}, "", "")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestDescribeAction_WhenActionExists_ItShouldReturnNilError(t *testing.T) {
	mock := &mockClient{
		getActionFn: func(_ context.Context, name string) (*client.Action, error) {
			if name != "get_pods" {
				t.Errorf("expected name 'get_pods', got %q", name)
			}
			return &client.Action{
				Name:          "get_pods",
				Scope:         "kube",
				Type:          "read",
				Description:   "List pods in a namespace",
				ExecutionMode: "sync",
				Params: []client.ActionParam{
					{Name: "namespace", Required: true, Description: "Target namespace"},
					{Name: "label_selector", Required: false, Description: "Label filter"},
				},
			}, nil
		},
	}

	global := newMockGlobalOpts(mock)
	err := describeActionCatalog(context.Background(), global, &catalogOptions{}, "get_pods")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDescribeAction_WhenActionHasCooldown_ItShouldReturnNilError(t *testing.T) {
	mock := &mockClient{
		getActionFn: func(_ context.Context, _ string) (*client.Action, error) {
			return &client.Action{
				Name:                 "delete_pod",
				Scope:                "kube",
				Type:                 "write",
				Description:          "Delete a specific pod",
				WriteCooldownSeconds: 60,
				TimeoutSeconds:       30,
				DryRunAction:         "get_pod",
				Authorization: client.ActionAuthorization{
					Approval:      []byte(`{"checks":{"title":"default","root_chain":true,"country":false}}`),
					RequestHours:  24,
					DispatchHours: 4,
				},
			}, nil
		},
	}

	global := newMockGlobalOpts(mock)
	err := describeActionCatalog(context.Background(), global, &catalogOptions{}, "delete_pod")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDescribeAction_WhenClientReturnsError_ItShouldPropagateError(t *testing.T) {
	mock := &mockClient{
		getActionFn: func(_ context.Context, _ string) (*client.Action, error) {
			return nil, &client.APIError{Code: "not_found", Reason: "action not found"}
		},
	}

	global := newMockGlobalOpts(mock)
	err := describeActionCatalog(context.Background(), global, &catalogOptions{}, "nonexistent")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestListActionCatalogOffline_WhenTargetTypeRC_ItShouldWriteMarkdownWithoutAPI(t *testing.T) {
	global := &GlobalOptions{OutputFormat: output.FormatMarkdown}
	opts := &catalogOptions{offline: true, targetType: actions.TargetTypeRC}

	stdout := captureStdout(t, func() {
		if err := listActionCatalogOffline(global, opts, "", ""); err != nil {
			t.Fatalf("listActionCatalogOffline: %v", err)
		}
	})

	if !strings.Contains(stdout, "## get_resource") {
		t.Fatalf("expected catalog body, got: %s", stdout[:minInt(200, len(stdout))])
	}
}

func TestListActionCatalog_WhenMarkdownWithoutOfflineFlag_ItShouldError(t *testing.T) {
	global := &GlobalOptions{OutputFormat: output.FormatMarkdown, APIURL: "https://zoa-api.test/"}
	opts := &catalogOptions{offline: false}
	err := listActionCatalog(context.Background(), global, opts, "", "")
	if err == nil || !strings.Contains(err.Error(), "--offline") {
		t.Fatalf("expected markdown offline error, got %v", err)
	}
}

func TestDescribeActionCatalog_WhenMarkdown_ItShouldRejectCatalogOnly(t *testing.T) {
	global := &GlobalOptions{OutputFormat: output.FormatMarkdown}
	opts := &catalogOptions{offline: true, targetType: targettype.RC}
	err := describeActionCatalog(context.Background(), global, opts, "get_resource")
	if err == nil || !strings.Contains(err.Error(), "-o markdown is only for the offline catalog") {
		t.Fatalf("expected catalog-only markdown error, got %v", err)
	}
	if !strings.Contains(err.Error(), "action catalog --offline -o markdown") {
		t.Fatalf("expected TA catalog hint, got %v", err)
	}
}

func TestDescribeActionCatalogOffline_WhenActionExists_ItShouldNotCallAPI(t *testing.T) {
	global := &GlobalOptions{OutputFormat: output.FormatJSON}
	opts := &catalogOptions{offline: true, targetType: targettype.RC}

	stdout := captureStdout(t, func() {
		if err := describeActionCatalogOffline(global, opts, "get_resource"); err != nil {
			t.Fatalf("describeActionCatalogOffline: %v", err)
		}
	})
	if !strings.Contains(stdout, `"name"`) || !strings.Contains(stdout, "get_resource") {
		t.Fatalf("unexpected output: %s", stdout)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	oldErr := os.Stderr
	os.Stderr, _ = os.Open(os.DevNull)
	fn()
	_ = w.Close()
	os.Stdout = old
	os.Stderr = oldErr
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(r)
	return buf.String()
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
