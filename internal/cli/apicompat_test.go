package cli

import (
	"context"
	"net/url"
	"testing"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
)

func seedAPIEnforcesActionListMine(baseURL string, enforced bool) {
	actionListMineProbeCache.Store(baseURL, enforced)
}

func TestAPIEnforcesActionListMine_WhenProbeReturnsConflict_ItShouldBeTrue(t *testing.T) {
	mock := &mockClient{baseURL: "https://probe-enforced.test/"}
	mock.listExecutionsFn = func(_ context.Context, query url.Values) (*client.ExecutionList, error) {
		if query.Get("operator") == actionListMineProbeOperator {
			return nil, &client.APIError{
				Code:   "invalid_query",
				Reason: "operator filter is not allowed with mine=true",
			}
		}
		return &client.ExecutionList{}, nil
	}
	if !apiEnforcesActionListMine(context.Background(), mock) {
		t.Fatal("expected mine enforcement when probe returns invalid_query")
	}
}

func TestActionListQueryCompat_WhenMineNotEnforced_ItShouldUseOperatorFilter(t *testing.T) {
	mock := &mockClient{
		baseURL:     "https://old-api.test/",
		operatorARN: "arn:aws:sts::1:assumed-role/sre-role/slopezma",
	}
	seedAPIEnforcesActionListMine(mock.baseURL, false)

	opts := &actionListOpts{mine: true, limit: 10}
	q := actionListQueryCompat(context.Background(), mock, opts)
	if q.Get("mine") != "" {
		t.Fatalf("expected mine removed on old API, got %q", q.Get("mine"))
	}
	if q.Get("operator") != "slopezma" {
		t.Fatalf("expected operator=slopezma, got %q", q.Get("operator"))
	}
}

func TestGetSessionWithCompat_WhenGetMissingRoute_ItShouldFindViaList(t *testing.T) {
	want := &client.Session{SessionID: "sess-1", Operator: "slopezma", Status: "active"}
	mock := &mockClient{
		getSessionFn: func(_ context.Context, id string) (*client.Session, error) {
			return nil, &client.APIError{Code: "not_found", Reason: "404 Not Found", HTTPStatus: 404}
		},
		listSessionsFn: func(_ context.Context, query url.Values) (*client.SessionList, error) {
			if query.Get("mine") != "true" {
				t.Fatalf("expected mine list first, got %q", query.Get("mine"))
			}
			return &client.SessionList{Items: []client.Session{*want}}, nil
		},
	}
	got, err := getSessionWithCompat(context.Background(), mock, "sess-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.SessionID != want.SessionID {
		t.Fatalf("got session %q", got.SessionID)
	}
}

func TestGetSessionWithCompat_WhenStructuredNotFound_ItShouldNotList(t *testing.T) {
	listCalled := false
	mock := &mockClient{
		getSessionFn: func(_ context.Context, _ string) (*client.Session, error) {
			return nil, sessionNotFoundError()
		},
		listSessionsFn: func(_ context.Context, _ url.Values) (*client.SessionList, error) {
			listCalled = true
			return &client.SessionList{}, nil
		},
	}
	_, err := getSessionWithCompat(context.Background(), mock, "missing")
	if !isSessionGetStructuredNotFound(err) {
		t.Fatalf("expected structured not found, got %v", err)
	}
	if listCalled {
		t.Fatal("should not fall back to list when GET returned session not found")
	}
}
