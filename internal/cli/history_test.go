package cli

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
)

// history_test.go covers list-vs-history behavior for action, session, and breakglass pillars.
// Cobra wiring lives in *_history.go; these tests exercise the shared list handlers with mine=false.

func TestListActionExecutions_WhenHistory_ItShouldNotSetMine(t *testing.T) {
	mock := &mockClient{baseURL: "https://action-history.test/"}
	seedAPIEnforcesActionListMine(mock.baseURL, true)
	mock.listExecutionsFn = func(_ context.Context, query url.Values) (*client.ExecutionList, error) {
		if query.Get("mine") == "true" {
			t.Fatal("history must not set mine=true")
		}
		if query.Get("operator") != "slopezma" {
			t.Fatalf("expected operator filter, got %q", query.Get("operator"))
		}
		return &client.ExecutionList{Items: []client.Execution{}}, nil
	}
	global := newMockGlobalOpts(mock)
	opts := &actionListOpts{mine: false, operator: "slopezma", limit: 20}
	if err := listActionExecutions(context.Background(), global, opts); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestListActionExecutions_WhenHistoryTable_ItShouldIncludeOperatorColumn(t *testing.T) {
	now := time.Now()
	mock := &mockClient{baseURL: "https://action-history-table.test/"}
	seedAPIEnforcesActionListMine(mock.baseURL, true)
	mock.listExecutionsFn = func(_ context.Context, _ url.Values) (*client.ExecutionList, error) {
		return &client.ExecutionList{
			Items: []client.Execution{{
				ID: "exec-hist-1", Action: "get_pods", Operator: "slopezma", TargetCluster: "regional",
				Status: "succeeded", Scope: "kube", CreatedAt: &now,
			}},
			Count: 1,
		}, nil
	}
	global := newMockGlobalOpts(mock)
	opts := &actionListOpts{mine: false, limit: 20}

	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	err = listActionExecutions(context.Background(), global, opts)
	_ = w.Close()
	os.Stdout = old
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(r)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "OPERATOR") {
		t.Fatalf("history table should include OPERATOR column, got:\n%s", out)
	}
	if !strings.Contains(out, "exec-hist-1") {
		t.Fatalf("expected row, got:\n%s", out)
	}
}

func TestListSessions_WhenHistory_ItShouldNotSetMine(t *testing.T) {
	mock := &mockClient{
		listSessionsFn: func(_ context.Context, query url.Values) (*client.SessionList, error) {
			if query.Get("mine") != "" {
				t.Fatal("history must not set mine=true")
			}
			if query.Get("operator") != "slopezma" {
				t.Fatalf("expected operator filter, got %q", query.Get("operator"))
			}
			return &client.SessionList{Items: []client.Session{}}, nil
		},
	}
	global := newMockGlobalOpts(mock)
	err := listSessions(context.Background(), global, sessionListOpts{
		deployment: "us-east-1",
		mine:       false,
		operator:   "slopezma",
		since:      "24h",
		limit:      50,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestPrintSessionTable_WhenHistory_ItShouldIncludeOperatorColumn(t *testing.T) {
	list := &client.SessionList{
		Items: []client.Session{{
			SessionID: "sess-1", Operator: "slopezma", TargetCluster: "regional",
			Status: "active", Reason: "TEST-1",
		}},
		Count: 1,
	}
	var buf bytes.Buffer
	opts := &GlobalOptions{}
	if err := printSessionTable(&buf, opts, "us-east-1", list, false); err != nil {
		t.Fatalf("printSessionTable: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "OPERATOR") {
		t.Fatalf("history table should include OPERATOR column, got:\n%s", out)
	}
	if !strings.Contains(out, "slopezma") {
		t.Fatalf("expected operator row value, got:\n%s", out)
	}
}

func TestListBreakglass_WhenHistory_ItShouldNotSetMine(t *testing.T) {
	mock := &mockClient{
		listBreakglassFn: func(_ context.Context, params *client.BreakglassListParams) (*client.BreakglassRequestList, error) {
			if params.Mine {
				t.Fatal("history must not set mine=true")
			}
			if params.Operator != "slopezma" {
				t.Fatalf("expected operator filter, got %q", params.Operator)
			}
			return &client.BreakglassRequestList{Items: []client.BreakglassRequest{}}, nil
		},
	}
	global := newMockGlobalOpts(mock)
	err := listBreakglassRequests(context.Background(), global, breakglassListOpts{
		mine:     false,
		operator: "slopezma",
		since:    "24h",
		limit:    50,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestPrintBreakglassRequestTable_WhenHistory_ItShouldIncludeOperatorColumn(t *testing.T) {
	list := &client.BreakglassRequestList{
		Count: 1,
		Items: []client.BreakglassRequest{{
			RequestID: "req-hist-1", Operator: "slopezma", Profile: "kube_read",
			TargetCluster: "regional", Status: "active", Reason: "ROSAENG-1",
			CreatedAt: "2026-01-15T10:00:00Z",
		}},
	}
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	global := &GlobalOptions{}
	err = printBreakglassRequestTable(global, list, false)
	_ = w.Close()
	os.Stdout = old
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(r)
	if err != nil {
		t.Fatalf("printBreakglassRequestTable: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "OPERATOR") {
		t.Fatalf("history table should include OPERATOR column, got:\n%s", out)
	}
	if !strings.Contains(out, "slopezma") {
		t.Fatalf("expected operator in row, got:\n%s", out)
	}
}
