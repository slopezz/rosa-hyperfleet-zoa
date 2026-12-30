package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/config"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
)

type breakglassGetIDStore struct {
	mockBreakglassServiceStore
	getID string
}

func (m *breakglassGetIDStore) Get(_ context.Context, id string) (*store.BreakglassRequest, error) {
	m.getID = id
	if m.req != nil && m.req.RequestID != id {
		return nil, nil
	}
	return m.req, nil
}

func TestHandleBreakglassRequestApprove_WhenCompoundPathID_ItShouldGetRawUUID(t *testing.T) {
	grantID := "fa1aa4b7-80cc-4502-87e5-8353bcad0ee1"
	bgStore := &breakglassGetIDStore{mockBreakglassServiceStore: mockBreakglassServiceStore{req: &store.BreakglassRequest{
		RequestID:        grantID,
		Profile:          "kube_write",
		Operator:         "alice",
		Status:           store.StatusPending,
		Approval:         store.WorkflowApprovalPending,
		RequestExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339Nano),
	}}}
	cfg := &config.Config{HandlerMode: "api", TargetCluster: testActivateTarget}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := New(cfg, &mockExecStore{}, &mockSessionStore{}, bgStore, &mockAuditStore{}, nil, nil, logger)
	h.approvalEngine = testApprovalEngine()

	path := PathBreakglassRequests + "/eph-regional%2F" + grantID + "/approve"
	headers := map[string]string{"__caller_arn": "arn:aws:sts::123456789012:assumed-role/sre-role/bob"}
	rr := doRequest(h, http.MethodPost, path, nil, headers)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rr.Code, rr.Body.String())
	}
	if bgStore.getID != grantID {
		t.Fatalf("Get id = %q, want raw uuid %q", bgStore.getID, grantID)
	}
}