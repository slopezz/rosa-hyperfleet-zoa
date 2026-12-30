package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
)

type mockExecutionAccessStore struct {
	items []*store.Execution
}

func (m *mockExecutionAccessStore) Create(context.Context, *store.Execution) error { return nil }
func (m *mockExecutionAccessStore) Get(context.Context, string) (*store.Execution, error) {
	return nil, nil
}
func (m *mockExecutionAccessStore) List(context.Context, string, int, *store.ListFilter) ([]*store.Execution, error) {
	return nil, nil
}
func (m *mockExecutionAccessStore) ListAll(_ context.Context, _ int, filter *store.ListFilter) ([]*store.Execution, error) {
	var out []*store.Execution
	for _, e := range m.items {
		if filter != nil {
			if filter.Operator != nil && e.Operator != *filter.Operator {
				continue
			}
			if filter.Approval != nil && e.Approval != *filter.Approval {
				continue
			}
		}
		out = append(out, e)
	}
	return out, nil
}
func (m *mockExecutionAccessStore) ListByTargetAndAction(context.Context, string, string, time.Time) ([]*store.Execution, error) {
	return nil, nil
}
func (m *mockExecutionAccessStore) CountActiveByTarget(context.Context, string) (int, error) {
	return 0, nil
}
func (m *mockExecutionAccessStore) TransitionStatus(context.Context, string, store.Status, store.Status) error {
	return nil
}
func (m *mockExecutionAccessStore) TransitionWithMetadata(context.Context, string, store.Status, store.Status, map[string]interface{}) error {
	return nil
}
func (m *mockExecutionAccessStore) QueryByStatus(context.Context, store.Status) ([]*store.Execution, error) {
	return nil, nil
}
func (m *mockExecutionAccessStore) QueryByStatusAndClass(context.Context, store.Status, string) ([]*store.Execution, error) {
	return nil, nil
}
func (m *mockExecutionAccessStore) QueryTerminal(context.Context, time.Duration) ([]*store.Execution, error) {
	return nil, nil
}
func (m *mockExecutionAccessStore) QueryByTargetAndStatus(context.Context, string, store.Status) ([]*store.Execution, error) {
	return nil, nil
}
func (m *mockExecutionAccessStore) QueryTerminalByTarget(context.Context, string, time.Duration) ([]*store.Execution, error) {
	return nil, nil
}
func (m *mockExecutionAccessStore) MarkCleaned(context.Context, string) error { return nil }

func TestAccessHandler_WhenExecutionHistory_ItShouldReturnFleetRows(t *testing.T) {
	h := testAccessHandler(&mockSessionStoreAccess{}, &mockTargetStoreAccess{})
	h.executionStore = &mockExecutionAccessStore{
		items: []*store.Execution{
			{ID: "e1", Operator: "alice", Approval: store.WorkflowApprovalPending},
			{ID: "e2", Operator: "bob", Approval: store.WorkflowApprovalPending},
		},
	}

	rr := doAccessRequest(h, http.MethodGet, "/api/v0/trusted-actions/runs?approval=pending&since=24h", nil, accessHeaders())
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp map[string]interface{}
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if int(resp["count"].(float64)) != 2 {
		t.Errorf("expected count 2, got %v", resp["count"])
	}
}

func TestAccessHandler_WhenExecutionList_ItShouldIncludeReviewerFieldsInJSON(t *testing.T) {
	h := testAccessHandler(&mockSessionStoreAccess{}, &mockTargetStoreAccess{})
	h.executionStore = &mockExecutionAccessStore{
		items: []*store.Execution{{
			ID:                "e1",
			Operator:          "slopezma",
			Approval:          store.WorkflowApprovalApproved,
			Reviewer:          "peer",
			ReviewedAt:        "2026-12-30T15:20:00.968745978Z",
			DispatchExpiresAt: "2026-12-30T19:00:00Z",
		}},
	}

	rr := doAccessRequest(h, http.MethodGet, "/api/v0/trusted-actions/runs?since=24h", nil, accessHeaders())
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, `"reviewer":"peer"`) {
		t.Fatalf("expected reviewer in JSON body, got %s", body)
	}
	if !strings.Contains(body, `"reviewed_at":"2026-12-30T15:20:00.968745978Z"`) {
		t.Fatalf("expected reviewed_at in JSON body, got %s", body)
	}
}

func TestAccessHandler_WhenExecutionListMine_ItShouldFilterOperator(t *testing.T) {
	h := testAccessHandler(&mockSessionStoreAccess{}, &mockTargetStoreAccess{})
	h.executionStore = &mockExecutionAccessStore{
		items: []*store.Execution{
			{ID: "e1", Operator: "slopezma", Approval: store.WorkflowApprovalPending},
			{ID: "e2", Operator: "bob", Approval: store.WorkflowApprovalPending},
		},
	}

	rr := doAccessRequest(h, http.MethodGet, "/api/v0/trusted-actions/runs?mine=true", nil, accessHeaders())
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp map[string]interface{}
	_ = json.NewDecoder(rr.Body).Decode(&resp)
	if int(resp["count"].(float64)) != 1 {
		t.Errorf("expected count 1 (mine), got %v", resp["count"])
	}
}

func TestAccessHandler_WhenBreakglassHistory_ItShouldReturnFleetRows(t *testing.T) {
	h := testAccessHandler(&mockSessionStoreAccess{}, &mockTargetStoreAccess{})
	h.breakglassStore = &mockBreakglassAccessStore{
		items: []*store.BreakglassRequest{
			{RequestID: "r1", Operator: "alice", Approval: store.WorkflowApprovalPending},
			{RequestID: "r2", Operator: "bob", Approval: store.WorkflowApprovalPending},
		},
	}

	rr := doAccessRequest(h, http.MethodGet, "/api/v0/breakglass/requests?approval=pending", nil, accessHeaders())
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp map[string]interface{}
	_ = json.NewDecoder(rr.Body).Decode(&resp)
	if int(resp["count"].(float64)) != 2 {
		t.Errorf("expected count 2, got %v", resp["count"])
	}
}

func TestAccessHandler_WhenExecutionListWithoutStore_ItShouldReturn503(t *testing.T) {
	h := testAccessHandler(&mockSessionStoreAccess{}, &mockTargetStoreAccess{})
	rr := doAccessRequest(h, http.MethodGet, "/api/v0/trusted-actions/runs", nil, accessHeaders())
	if rr.Code != http.StatusServiceUnavailable {
		t.Errorf("expected 503, got %d", rr.Code)
	}
}
