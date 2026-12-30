package cli

import (
	"context"
	"net/http"
	"net/url"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
)

// APIClient defines the operations the CLI needs from the ZOA API.
// Extracted as an interface to enable testing without real AWS credentials.
type APIClient interface {
	BaseURL() string
	OperatorARN() string

	Dispatch(ctx context.Context, action string, req *client.DispatchRequest) (*client.DispatchResponse, error)
	GetExecution(ctx context.Context, id string, include string) (*client.Execution, error)
	ListExecutions(ctx context.Context, query url.Values) (*client.ExecutionList, error)
	GetAction(ctx context.Context, name string) (*client.Action, error)
	ListActions(ctx context.Context, query url.Values) (*client.ActionList, error)
	ListAudit(ctx context.Context, query url.Values) (*client.AuditList, error)
	ServerVersion(ctx context.Context) (*client.ServerVersionInfo, error)
	RawGet(ctx context.Context, path string) (*http.Response, error)

	// Access / Boundary methods
	ListTargets(ctx context.Context) (*client.TargetList, error)
	ListTargetsByDeployment(ctx context.Context, deployment string) (*client.TargetList, error)
	SessionStart(ctx context.Context, req *client.SessionStartRequest) (*client.SessionStartResponse, error)
	SessionTerminate(ctx context.Context, sessionID string) error
	SessionJoin(ctx context.Context, sessionID string) (*client.SessionJoinResponse, error)
	SessionExecAttached(ctx context.Context, sessionID, execSessionID string) error
	ListSessions(ctx context.Context, query url.Values) (*client.SessionList, error)
	GetSession(ctx context.Context, sessionID string) (*client.Session, error)

	ListBreakglassProfiles(ctx context.Context, query url.Values) (*client.BreakglassProfileList, error)
	GetBreakglassProfile(ctx context.Context, profileName string) (*client.ProfileMetadata, error)
	CreateBreakglassRequest(ctx context.Context, profileName, reason string) (*client.BreakglassRequest, error)
	GetBreakglassRequest(ctx context.Context, id string) (*client.BreakglassRequest, error)
	ListBreakglassRequests(ctx context.Context, params *client.BreakglassListParams) (*client.BreakglassRequestList, error)
	ActivateBreakglass(ctx context.Context, id string) (*client.BreakglassActivateResponse, error)
	ApproveBreakglass(ctx context.Context, compoundOrID string) (*client.BreakglassRequest, error)
	RejectBreakglass(ctx context.Context, compoundOrID string) (*client.BreakglassRequest, error)
	ApproveExecution(ctx context.Context, compoundOrID string) (*client.Execution, error)
	RejectExecution(ctx context.Context, compoundOrID string) (*client.Execution, error)
	DispatchExecution(ctx context.Context, executionID string, req *client.DispatchRequest) (*client.DispatchResponse, error)
}

// Verify *client.Client satisfies APIClient at compile time.
var _ APIClient = (*client.Client)(nil)
