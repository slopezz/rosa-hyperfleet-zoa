package api

import (
	"context"
	"testing"
	"time"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
)

type mockBreakglassServiceStore struct {
	req *store.BreakglassRequest
}

func (m *mockBreakglassServiceStore) Create(context.Context, *store.BreakglassRequest) error {
	return nil
}
func (m *mockBreakglassServiceStore) Get(context.Context, string) (*store.BreakglassRequest, error) {
	return m.req, nil
}
func (m *mockBreakglassServiceStore) ListByOperator(context.Context, string, *store.BreakglassFilter) ([]*store.BreakglassRequest, error) {
	return nil, nil
}
func (m *mockBreakglassServiceStore) ListAll(context.Context, *store.BreakglassFilter) ([]*store.BreakglassRequest, error) {
	return nil, nil
}
func (m *mockBreakglassServiceStore) QueryByTargetAndStatus(context.Context, string, store.Status) ([]*store.BreakglassRequest, error) {
	return nil, nil
}
func (m *mockBreakglassServiceStore) MarkCleaned(context.Context, string) error { return nil }

func (m *mockBreakglassServiceStore) AppendActivateEvent(context.Context, string, store.ActivateEvent) error {
	return nil
}

func (m *mockBreakglassServiceStore) Transition(_ context.Context, _ string, from, to store.Status, updates map[string]interface{}) error {
	if m.req.Status != from {
		return context.Canceled
	}
	m.req.Status = to
	applyBreakglassUpdates(m.req, updates)
	return nil
}

func applyBreakglassUpdates(req *store.BreakglassRequest, updates map[string]interface{}) {
	for k, v := range updates {
		switch k {
		case "approval":
			req.Approval = v.(string)
		case "grantExpiresAt":
			req.GrantExpiresAt = v.(string)
		case "reviewer":
			req.Reviewer = v.(string)
		case "reviewedAt":
			req.ReviewedAt = v.(string)
		case "expiredAt":
			req.ExpiredAt = v.(string)
		}
	}
}

func testApprovalEngine() *approval.Engine {
	return &approval.Engine{
		Settings: approval.Settings{EnforceReviewerRootChain: false},
		Directory: approval.Directory{
			"bob":      {UID: "bob", Title: "Director, Engineering"},
			"alice":    {UID: "alice", Title: "Associate Software Engineer"},
			"slopezma": {UID: "slopezma", Title: "Director, Engineering"},
		},
	}
}

func TestApproveBreakglassRequest_WhenSelfApprove_ItShouldFail(t *testing.T) {
	req := &store.BreakglassRequest{
		RequestID:        "id-1",
		Profile:          "kube_read",
		Operator:         "alice",
		Status:           store.StatusPending,
		Approval:         store.WorkflowApprovalPending,
		RequestExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339Nano),
	}
	st := &mockBreakglassServiceStore{req: req}
	err := ApproveBreakglassRequest(context.Background(), testApprovalEngine(), st, req, "alice")
	if err == nil || !approval.IsSelfApproval(err) {
		t.Fatalf("expected self approval error, got %v", err)
	}
}

func TestApproveBreakglassRequest_WhenPeerApprove_ItShouldSetReviewerFields(t *testing.T) {
	req := &store.BreakglassRequest{
		RequestID:        "id-2",
		Profile:          "kube_read",
		Operator:         "alice",
		Status:           store.StatusPending,
		Approval:         store.WorkflowApprovalPending,
		RequestExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339Nano),
	}
	st := &mockBreakglassServiceStore{req: req}
	if err := ApproveBreakglassRequest(context.Background(), testApprovalEngine(), st, req, "bob"); err != nil {
		t.Fatal(err)
	}
	if st.req.Approval != store.WorkflowApprovalApproved {
		t.Fatalf("approval %q", st.req.Approval)
	}
	if st.req.Status != store.StatusPending {
		t.Fatalf("status should stay pending, got %q", st.req.Status)
	}
	if st.req.Reviewer != "bob" || st.req.ReviewedAt == "" {
		t.Fatalf("reviewer: uid=%q at=%q", st.req.Reviewer, st.req.ReviewedAt)
	}
}
