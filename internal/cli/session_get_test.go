package cli

import (
	"bytes"
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
)

func TestGetSessionWithCompat_WhenDirectGetSucceeds_ItShouldNotList(t *testing.T) {
	want := &client.Session{SessionID: "sess-1", Operator: "slopezma", Status: "active"}
	listCalled := false
	mock := &mockClient{
		getSessionFn: func(_ context.Context, id string) (*client.Session, error) {
			if id != "sess-1" {
				t.Fatalf("unexpected id %q", id)
			}
			return want, nil
		},
		listSessionsFn: func(_ context.Context, _ url.Values) (*client.SessionList, error) {
			listCalled = true
			return &client.SessionList{}, nil
		},
	}
	got, err := getSessionWithCompat(context.Background(), mock, "sess-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.SessionID != want.SessionID {
		t.Fatalf("got session %q", got.SessionID)
	}
	if listCalled {
		t.Fatal("should not list when direct get succeeds")
	}
}

func TestRenderSessionGetHuman_WhenSessionPresent_ItShouldPrintFields(t *testing.T) {
	s := &client.Session{
		SessionID: "raw-uuid", TargetCluster: "regional", Status: "active",
		Reason: "ROSAENG-1", Operator: "slopezma",
	}
	var buf bytes.Buffer
	renderSessionGetHuman(&buf, "us-east-1/raw-uuid", s)
	out := buf.String()
	for _, want := range []string{"SESSION ID: us-east-1/raw-uuid", "TARGET:     regional", "OPERATOR:   slopezma", "REASON:     ROSAENG-1"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in output:\n%s", want, out)
		}
	}
}
