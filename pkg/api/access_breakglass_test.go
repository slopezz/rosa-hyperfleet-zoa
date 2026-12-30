package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
)

type mockBreakglassAccessStore struct {
	req   *store.BreakglassRequest
	items []*store.BreakglassRequest
}

func (m *mockBreakglassAccessStore) Create(context.Context, *store.BreakglassRequest) error {
	return nil
}
func (m *mockBreakglassAccessStore) Get(_ context.Context, id string) (*store.BreakglassRequest, error) {
	if m.req != nil && m.req.RequestID == id {
		return m.req, nil
	}
	return nil, nil
}
func (m *mockBreakglassAccessStore) ListByOperator(context.Context, string, *store.BreakglassFilter) ([]*store.BreakglassRequest, error) {
	return nil, nil
}
func (m *mockBreakglassAccessStore) ListAll(_ context.Context, filter *store.BreakglassFilter) ([]*store.BreakglassRequest, error) {
	src := m.items
	if len(src) == 0 && m.req != nil {
		src = []*store.BreakglassRequest{m.req}
	}
	var out []*store.BreakglassRequest
	for _, item := range src {
		if filter != nil {
			if filter.Operator != nil && item.Operator != *filter.Operator {
				continue
			}
			if filter.Approval != nil && item.Approval != *filter.Approval {
				continue
			}
		}
		out = append(out, item)
	}
	return out, nil
}
func (m *mockBreakglassAccessStore) Transition(_ context.Context, _ string, from, to store.Status, updates map[string]interface{}) error {
	if m.req == nil || m.req.Status != from {
		return context.Canceled
	}
	m.req.Status = to
	if v, ok := updates["reviewer"]; ok {
		m.req.Reviewer = v.(string)
	}
	if v, ok := updates["approval"]; ok {
		m.req.Approval = v.(string)
	}
	return nil
}
func (m *mockBreakglassAccessStore) QueryByTargetAndStatus(context.Context, string, store.Status) ([]*store.BreakglassRequest, error) {
	return nil, nil
}
func (m *mockBreakglassAccessStore) MarkCleaned(context.Context, string) error { return nil }

func (m *mockBreakglassAccessStore) AppendActivateEvent(context.Context, string, store.ActivateEvent) error {
	return nil
}

func TestAccessHandler_WhenApproveCompoundID_ItShouldResolveRawRequest(t *testing.T) {
	bg := &store.BreakglassRequest{
		RequestID:        "550e8400-e29b-41d4-a716-446655440000",
		Profile:          "kube_read",
		Operator:         "requester",
		Status:           store.StatusPending,
		Approval:         store.WorkflowApprovalPending,
		RequestExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339Nano),
	}
	h := testAccessHandler(&mockSessionStoreAccess{}, &mockTargetStoreAccess{})
	h.breakglassStore = &mockBreakglassAccessStore{req: bg}
	h.approvalEngine = testApprovalEngine()
	h.cfg.DeploymentName = "eph-rc"

	rec := doAccessRequest(h, http.MethodPost, "/api/v0/breakglass/requests/eph-rc%2F550e8400-e29b-41d4-a716-446655440000/approve", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if bg.Status != store.StatusPending {
		t.Fatalf("expected lifecycle pending after approve, got %s", bg.Status)
	}
	if bg.Approval != store.WorkflowApprovalApproved {
		t.Fatalf("expected approval approved, got %s", bg.Approval)
	}
}
