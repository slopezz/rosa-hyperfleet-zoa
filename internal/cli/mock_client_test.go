package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/client"
)

type mockClient struct {
	baseURL     string
	operatorARN string

	dispatchFn             func(ctx context.Context, action string, req *client.DispatchRequest) (*client.DispatchResponse, error)
	getExecutionFn         func(ctx context.Context, id string, include string) (*client.Execution, error)
	listExecutionsFn       func(ctx context.Context, query url.Values) (*client.ExecutionList, error)
	getActionFn            func(ctx context.Context, name string) (*client.Action, error)
	listActionsFn          func(ctx context.Context) (*client.ActionList, error)
	listAuditFn            func(ctx context.Context, query url.Values) (*client.AuditList, error)
	serverVersionFn        func(ctx context.Context) (*client.ServerVersionInfo, error)
	rawGetFn               func(ctx context.Context, path string) (*http.Response, error)
	listTargetsFn          func(ctx context.Context) (*client.TargetList, error)
	listTargetsByDepFn     func(ctx context.Context, deployment string) (*client.TargetList, error)
	sessionStartFn         func(ctx context.Context, req *client.SessionStartRequest) (*client.SessionStartResponse, error)
	sessionStopFn          func(ctx context.Context, sessionID string) error
	sessionJoinFn          func(ctx context.Context, sessionID string) (*client.SessionJoinResponse, error)
	listSessionsFn         func(ctx context.Context, query url.Values) (*client.SessionList, error)
	getSessionFn           func(ctx context.Context, sessionID string) (*client.Session, error)
	createBreakglassFn     func(ctx context.Context, scope, reason string) (*client.BreakglassRequest, error)
	listBreakglassFn       func(ctx context.Context, params *client.BreakglassListParams) (*client.BreakglassRequestList, error)
	getBreakglassProfileFn func(ctx context.Context, name string) (*client.ProfileMetadata, error)
	approveBreakglassFn    func(ctx context.Context, compoundOrID string) (*client.BreakglassRequest, error)
}

func (m *mockClient) BaseURL() string {
	if m.baseURL != "" {
		return m.baseURL
	}
	return "https://mock.example/"
}

func (m *mockClient) OperatorARN() string {
	if m.operatorARN != "" {
		return m.operatorARN
	}
	return "arn:aws:sts::123456789012:assumed-role/sre-role/slopezma"
}

func (m *mockClient) Dispatch(ctx context.Context, action string, req *client.DispatchRequest) (*client.DispatchResponse, error) {
	if m.dispatchFn != nil {
		return m.dispatchFn(ctx, action, req)
	}
	return nil, fmt.Errorf("Dispatch not mocked")
}

func (m *mockClient) GetExecution(ctx context.Context, id string, include string) (*client.Execution, error) {
	if m.getExecutionFn != nil {
		return m.getExecutionFn(ctx, id, include)
	}
	return nil, fmt.Errorf("GetExecution not mocked")
}

func (m *mockClient) ListExecutions(ctx context.Context, query url.Values) (*client.ExecutionList, error) {
	if m.listExecutionsFn != nil {
		return m.listExecutionsFn(ctx, query)
	}
	return nil, fmt.Errorf("ListExecutions not mocked")
}

func (m *mockClient) GetAction(ctx context.Context, name string) (*client.Action, error) {
	if m.getActionFn != nil {
		return m.getActionFn(ctx, name)
	}
	return nil, fmt.Errorf("GetAction not mocked")
}

func (m *mockClient) ListActions(ctx context.Context, _ url.Values) (*client.ActionList, error) {
	if m.listActionsFn != nil {
		return m.listActionsFn(ctx)
	}
	return nil, fmt.Errorf("ListActions not mocked")
}

func (m *mockClient) ListAudit(ctx context.Context, query url.Values) (*client.AuditList, error) {
	if m.listAuditFn != nil {
		return m.listAuditFn(ctx, query)
	}
	return nil, fmt.Errorf("ListAudit not mocked")
}

func (m *mockClient) ServerVersion(ctx context.Context) (*client.ServerVersionInfo, error) {
	if m.serverVersionFn != nil {
		return m.serverVersionFn(ctx)
	}
	return nil, fmt.Errorf("ServerVersion not mocked")
}

func (m *mockClient) RawGet(ctx context.Context, path string) (*http.Response, error) {
	if m.rawGetFn != nil {
		return m.rawGetFn(ctx, path)
	}
	return nil, fmt.Errorf("RawGet not mocked")
}

func (m *mockClient) ListTargets(ctx context.Context) (*client.TargetList, error) {
	if m.listTargetsFn != nil {
		return m.listTargetsFn(ctx)
	}
	return nil, fmt.Errorf("ListTargets not mocked")
}

func (m *mockClient) ListTargetsByDeployment(ctx context.Context, deployment string) (*client.TargetList, error) {
	if m.listTargetsByDepFn != nil {
		return m.listTargetsByDepFn(ctx, deployment)
	}
	return nil, fmt.Errorf("ListTargetsByDeployment not mocked")
}

func (m *mockClient) SessionStart(ctx context.Context, req *client.SessionStartRequest) (*client.SessionStartResponse, error) {
	if m.sessionStartFn != nil {
		return m.sessionStartFn(ctx, req)
	}
	return nil, fmt.Errorf("SessionStart not mocked")
}

func (m *mockClient) SessionTerminate(ctx context.Context, sessionID string) error {
	if m.sessionStopFn != nil {
		return m.sessionStopFn(ctx, sessionID)
	}
	return fmt.Errorf("SessionTerminate not mocked")
}

func (m *mockClient) SessionJoin(ctx context.Context, sessionID string) (*client.SessionJoinResponse, error) {
	if m.sessionJoinFn != nil {
		return m.sessionJoinFn(ctx, sessionID)
	}
	return nil, fmt.Errorf("SessionJoin not mocked")
}

func (m *mockClient) SessionExecAttached(ctx context.Context, sessionID, execSessionID string) error {
	return nil
}

func (m *mockClient) ListSessions(ctx context.Context, query url.Values) (*client.SessionList, error) {
	if m.listSessionsFn != nil {
		return m.listSessionsFn(ctx, query)
	}
	return nil, fmt.Errorf("ListSessions not mocked")
}

func (m *mockClient) GetSession(ctx context.Context, sessionID string) (*client.Session, error) {
	if m.getSessionFn != nil {
		return m.getSessionFn(ctx, sessionID)
	}
	return nil, fmt.Errorf("GetSession not mocked")
}

func (m *mockClient) ListBreakglassProfiles(context.Context, url.Values) (*client.BreakglassProfileList, error) {
	return nil, fmt.Errorf("ListBreakglassProfiles not mocked")
}

func (m *mockClient) GetBreakglassProfile(ctx context.Context, name string) (*client.ProfileMetadata, error) {
	if m.getBreakglassProfileFn != nil {
		return m.getBreakglassProfileFn(ctx, name)
	}
	return nil, fmt.Errorf("GetBreakglassProfile not mocked")
}

func (m *mockClient) CreateBreakglassRequest(ctx context.Context, scope, reason string) (*client.BreakglassRequest, error) {
	if m.createBreakglassFn != nil {
		return m.createBreakglassFn(ctx, scope, reason)
	}
	return nil, fmt.Errorf("CreateBreakglassRequest not mocked")
}

func (m *mockClient) GetBreakglassRequest(context.Context, string) (*client.BreakglassRequest, error) {
	return nil, fmt.Errorf("GetBreakglassRequest not mocked")
}

func (m *mockClient) ListBreakglassRequests(ctx context.Context, params *client.BreakglassListParams) (*client.BreakglassRequestList, error) {
	if m.listBreakglassFn != nil {
		return m.listBreakglassFn(ctx, params)
	}
	return nil, fmt.Errorf("ListBreakglassRequests not mocked")
}

func (m *mockClient) ActivateBreakglass(context.Context, string) (*client.BreakglassActivateResponse, error) {
	return nil, fmt.Errorf("ActivateBreakglass not mocked")
}

func (m *mockClient) ApproveBreakglass(ctx context.Context, compoundOrID string) (*client.BreakglassRequest, error) {
	if m.approveBreakglassFn != nil {
		return m.approveBreakglassFn(ctx, compoundOrID)
	}
	return nil, fmt.Errorf("ApproveBreakglass not mocked")
}

func (m *mockClient) RejectBreakglass(context.Context, string) (*client.BreakglassRequest, error) {
	return nil, fmt.Errorf("RejectBreakglass not mocked")
}

func (m *mockClient) ApproveExecution(context.Context, string) (*client.Execution, error) {
	return nil, fmt.Errorf("ApproveExecution not mocked")
}

func (m *mockClient) RejectExecution(context.Context, string) (*client.Execution, error) {
	return nil, fmt.Errorf("RejectExecution not mocked")
}

func (m *mockClient) DispatchExecution(context.Context, string, *client.DispatchRequest) (*client.DispatchResponse, error) {
	return nil, fmt.Errorf("DispatchExecution not mocked")
}

func newMockGlobalOpts(mock *mockClient) *GlobalOptions {
	return &GlobalOptions{
		APIURL: "https://test.lambda-url.us-east-1.on.aws",
		ClientFactory: func(_ *GlobalOptions) (APIClient, error) {
			return mock, nil
		},
	}
}
