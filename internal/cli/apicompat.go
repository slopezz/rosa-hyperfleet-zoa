package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
)

// API fallbacks when a new CLI talks to older Lambdas (seaplane e2e: CLI @ main, images lag).
// session get on Access; action list mine=true on API. Not used for in-boundary `zoa run`.

const (
	actionListMineProbeOperator = "__zoa_cli_mine_support_probe__"
	sessionListFallbackSince    = "90d"
	sessionListFallbackLimit    = 200
)

var actionListMineProbeCache sync.Map // api base URL → bool (true when mine=true is enforced server-side)

type clientWithMeta interface {
	APIClient
	OperatorARN() string
	BaseURL() string
}

func clientOperatorARN(c APIClient) string {
	if mc, ok := c.(clientWithMeta); ok {
		return mc.OperatorARN()
	}
	return ""
}

func clientBaseURL(c APIClient) string {
	if mc, ok := c.(clientWithMeta); ok {
		return mc.BaseURL()
	}
	return ""
}

// extractSREIdentity parses an STS assumed-role ARN into (username, role).
func extractSREIdentity(operatorARN string) (username, role string, err error) {
	if operatorARN == "" {
		return "", "", fmt.Errorf("empty operator ARN")
	}
	if !strings.Contains(operatorARN, "assumed-role") {
		return "", "", fmt.Errorf("not an assumed-role ARN")
	}
	parts := strings.Split(operatorARN, "/")
	if len(parts) < 3 {
		return "", "", fmt.Errorf("invalid assumed-role ARN format")
	}
	username = parts[len(parts)-1]
	role = parts[len(parts)-2]
	if username == "" {
		return "", "", fmt.Errorf("empty session name in ARN")
	}
	return username, role, nil
}

func operatorUsernameForMineList(c APIClient) string {
	if op := strings.TrimSpace(os.Getenv("ZOA_OPERATOR")); op != "" {
		return op
	}
	if u, _, err := extractSREIdentity(clientOperatorARN(c)); err == nil {
		return u
	}
	return ""
}

func apiEnforcesActionListMine(ctx context.Context, c APIClient) bool {
	key := clientBaseURL(c)
	if key == "" {
		return true
	}
	if v, ok := actionListMineProbeCache.Load(key); ok {
		return v.(bool)
	}
	q := url.Values{}
	q.Set("mine", "true")
	q.Set("operator", actionListMineProbeOperator)
	q.Set("limit", "1")
	_, err := c.ListExecutions(ctx, q)
	enforced := apiErrorIsMineOperatorConflict(err)
	actionListMineProbeCache.Store(key, enforced)
	return enforced
}

func apiErrorIsMineOperatorConflict(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.Code == "invalid_query" &&
		strings.Contains(apiErr.Reason, "operator filter is not allowed")
}

// actionListQueryCompat adjusts the list query when mine=true is not enforced on an older API Lambda.
// New APIs keep mine=true; old APIs use ?operator= (same filter Access/API used before mine existed).
func actionListQueryCompat(ctx context.Context, c APIClient, opts *actionListOpts) url.Values {
	query := actionListQuery(opts)
	if !opts.mine || apiEnforcesActionListMine(ctx, c) {
		return query
	}
	query.Del("mine")
	if opts.operator != "" {
		return query
	}
	if op := operatorUsernameForMineList(c); op != "" {
		query.Set("operator", op)
	}
	return query
}

func filterExecutionsByOperator(items []client.Execution, operator string) []client.Execution {
	if operator == "" {
		return items
	}
	out := make([]client.Execution, 0, len(items))
	for _, e := range items {
		if e.Operator == operator {
			out = append(out, e)
		}
	}
	return out
}

func isSessionGetStructuredNotFound(err error) bool {
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.Code == "not_found" && strings.Contains(apiErr.Reason, "session not found")
}

func shouldFallbackSessionGet(err error) bool {
	if err == nil {
		return false
	}
	if isSessionGetStructuredNotFound(err) {
		return false
	}
	var apiErr *client.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.HTTPStatus {
		case http.StatusNotFound, http.StatusMethodNotAllowed:
			return true
		}
		return apiErr.Code == "not_found"
	}
	return true
}

func sessionNotFoundError() error {
	return &client.APIError{
		Code:       "not_found",
		Reason:     "session not found",
		Surface:    client.APISurfaceAccess,
		HTTPStatus: http.StatusNotFound,
	}
}

func findSessionViaList(ctx context.Context, c APIClient, rawID string) (*client.Session, error) {
	phases := []bool{true, false}
	var lastErr error
	for _, mine := range phases {
		q := url.Values{}
		if mine {
			q.Set("mine", "true")
		}
		q.Set("since", sessionListFallbackSince)
		q.Set("limit", fmt.Sprintf("%d", sessionListFallbackLimit))
		list, err := c.ListSessions(ctx, q)
		if err != nil {
			lastErr = err
			continue
		}
		for i := range list.Items {
			if list.Items[i].SessionID == rawID {
				s := list.Items[i]
				return &s, nil
			}
		}
	}
	if lastErr != nil {
		return nil, fmt.Errorf("listing sessions: %w", lastErr)
	}
	return nil, sessionNotFoundError()
}

func getSessionWithCompat(ctx context.Context, c APIClient, rawID string) (*client.Session, error) {
	session, err := c.GetSession(ctx, rawID)
	if err == nil {
		return session, nil
	}
	if !shouldFallbackSessionGet(err) {
		return nil, err
	}
	return findSessionViaList(ctx, c, rawID)
}
