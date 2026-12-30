package scheduler

import (
	"context"
	"testing"
	"time"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
)

func TestExpireApprovalBreakglass_WhenPendingExpired_ItShouldMarkExpired(t *testing.T) {
	past := time.Now().Add(-time.Hour).Format(time.RFC3339Nano)
	mock := &mockBreakglassStore{
		items: []*store.BreakglassRequest{
			{
				RequestID:        "req-1",
				TargetCluster:    "mc01",
				Status:           store.StatusPending,
				RequestExpiresAt: past,
			},
		},
	}
	r := newReconcilerWithBreakglass(t, mock, nil, "mc01")
	if err := r.expireApprovalBreakglass(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.items[0].Status != store.StatusExpired {
		t.Fatalf("expected expired, got %s", mock.items[0].Status)
	}
}

func TestExpireApprovalBreakglass_WhenPendingApprovedPastGrantExpires_ItShouldMarkExpired(t *testing.T) {
	past := time.Now().Add(-time.Hour).Format(time.RFC3339Nano)
	mock := &mockBreakglassStore{
		items: []*store.BreakglassRequest{
			{
				RequestID:        "req-approved-pending",
				TargetCluster:    "mc01",
				Status:           store.StatusPending,
				Approval:         store.WorkflowApprovalApproved,
				GrantExpiresAt:   past,
				RequestExpiresAt: time.Now().Add(24 * time.Hour).Format(time.RFC3339Nano),
			},
		},
	}
	r := newReconcilerWithBreakglass(t, mock, nil, "mc01")
	if err := r.expireApprovalBreakglass(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.items[0].Status != store.StatusExpired {
		t.Fatalf("expected expired, got %s", mock.items[0].Status)
	}
}

func TestExpireApprovalBreakglass_WhenActiveGrantExpired_ItShouldExpireWithoutChangingApproval(t *testing.T) {
	past := time.Now().Add(-time.Hour).Format(time.RFC3339Nano)
	mock := &mockBreakglassStore{
		items: []*store.BreakglassRequest{
			{
				RequestID:      "req-2",
				TargetCluster:  "mc01",
				Status:         store.StatusActive,
				GrantExpiresAt: past,
				Approval:       store.WorkflowApprovalApproved,
				Reviewer:       "bob",
			},
		},
	}
	r := newReconcilerWithBreakglass(t, mock, nil, "mc01")
	if err := r.expireApprovalBreakglass(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.items[0].Status != store.StatusExpired {
		t.Fatalf("expected expired status, got %s", mock.items[0].Status)
	}
	if mock.items[0].Approval != store.WorkflowApprovalApproved {
		t.Fatalf("expected approval frozen, got %s", mock.items[0].Approval)
	}
	if mock.items[0].Reviewer != "bob" {
		t.Fatalf("expected reviewer unchanged, got %q", mock.items[0].Reviewer)
	}
	if mock.items[0].ExpiredAt == "" {
		t.Fatal("expected expired_at to be set")
	}
}

func TestApprovalWindowCutoffBreakglass_WhenStatusActive_ItShouldUseGrantExpiresAt(t *testing.T) {
	got := approvalWindowCutoffBreakglass(&store.BreakglassRequest{
		Status:         store.StatusActive,
		GrantExpiresAt: "grant-clock",
	})
	if got != "grant-clock" {
		t.Fatalf("got %q", got)
	}
}
