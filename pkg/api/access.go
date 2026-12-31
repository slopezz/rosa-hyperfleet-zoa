package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/google/uuid"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/version"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/boundaryexec"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/config"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/execcreds"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/metrics"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/reason"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/targetroles"
)

// ECSAPI abstracts ECS operations for testability.
type ECSAPI interface {
	RunTask(ctx context.Context, input *RunTaskInput) (*RunTaskOutput, error)
	StopTask(ctx context.Context, input *StopTaskInput) error
}

// ECSClientFactory resolves an ECS client for a boundary target (RC local or MC cross-account).
type ECSClientFactory func(ctx context.Context, target *store.Target) (ECSAPI, error)

// RunTaskInput holds parameters for running an ECS task.
type RunTaskInput struct {
	Cluster        string
	TaskDefinition string
	Subnets        []string
	SecurityGroup  string
	Environment    map[string]string
	Tags           map[string]string
}

// RunTaskOutput holds the result of running an ECS task.
type RunTaskOutput struct {
	TaskArn string
	TaskID  string
}

// StopTaskInput holds parameters for stopping an ECS task.
type StopTaskInput struct {
	Cluster string
	TaskArn string
	Reason  string
}

// ExecCredentialVendor vends ECS Exec credentials scoped to one boundary task.
type ExecCredentialVendor interface {
	VendForTask(ctx context.Context, execRoleARN, username, clusterARN, taskARN, kmsKeyARN string) (*execcreds.APICredentials, error)
}

// AccessHandler handles HTTP requests for the access Lambda mode.
type AccessHandler struct {
	cfg             *config.Config
	sessionStore    store.SessionStore
	targetStore     store.TargetStore
	breakglassStore store.BreakglassStore
	executionStore  store.ExecutionStore
	auditStore      store.AuditStore
	ecsClient       ECSAPI
	ecsFactory      ECSClientFactory
	execVendor      ExecCredentialVendor
	approvalEngine  *approval.Engine
	logger          *slog.Logger
	mux             *http.ServeMux
}

// AccessDeps holds the dependencies for creating an AccessHandler.
type AccessDeps struct {
	Cfg             *config.Config
	SessionStore    store.SessionStore
	TargetStore     store.TargetStore
	BreakglassStore store.BreakglassStore
	ExecutionStore  store.ExecutionStore
	AuditStore      store.AuditStore
	ECSClient       ECSAPI
	ECSFactory      ECSClientFactory
	ExecVendor      ExecCredentialVendor
	ApprovalS3      S3Getter
	Logger          *slog.Logger
}

// NewAccessHandler creates a new AccessHandler and registers its routes.
func NewAccessHandler(deps AccessDeps) *AccessHandler {
	h := &AccessHandler{
		cfg:             deps.Cfg,
		sessionStore:    deps.SessionStore,
		targetStore:     deps.TargetStore,
		breakglassStore: deps.BreakglassStore,
		executionStore:  deps.ExecutionStore,
		auditStore:      deps.AuditStore,
		ecsClient:       deps.ECSClient,
		ecsFactory:      deps.ECSFactory,
		execVendor:      deps.ExecVendor,
		approvalEngine:  newApprovalEngine(deps.Cfg, deps.ApprovalS3, deps.Logger),
		logger:          deps.Logger,
		mux:             http.NewServeMux(),
	}
	h.registerRoutes()
	return h
}

func (h *AccessHandler) registerRoutes() {
	h.mux.HandleFunc("GET "+PathHealth, func(w http.ResponseWriter, _ *http.Request) {
		setAccessMetricsDeployment(w, h)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	h.mux.HandleFunc("GET "+PathVersion, func(w http.ResponseWriter, _ *http.Request) {
		setAccessMetricsDeployment(w, h)
		info := version.Get()
		writeJSON(w, http.StatusOK, struct {
			version.Info
			Mode string `json:"mode"`
		}{Info: info, Mode: "access"})
	})

	h.mux.HandleFunc("POST "+PathSessionsStart, h.handleSessionStart)
	h.mux.HandleFunc("GET "+PathSessions, h.handleSessionList)
	h.mux.HandleFunc("GET "+PathSessionsByID, h.handleSessionGet)
	h.mux.HandleFunc("POST "+PathSessionsTerminate+"{id}", h.handleSessionTerminate)
	h.mux.HandleFunc("POST "+PathSessionsJoin+"{id}", h.handleSessionJoin)
	h.mux.HandleFunc("POST "+PathSessionsExecAttach+"{id}", h.handleSessionExecAttached)

	h.mux.HandleFunc("GET "+PathTargets, h.handleTargetList)

	h.mux.HandleFunc("GET "+PathActionRuns, h.handleAccessExecutionList)
	h.mux.HandleFunc("GET "+PathBreakglassRequests, h.handleAccessBreakglassList)

	h.mux.HandleFunc("POST "+PathBreakglassRequestApprove, h.handleAccessBreakglassApprove)
	h.mux.HandleFunc("POST "+PathBreakglassRequestReject, h.handleAccessBreakglassReject)
	h.mux.HandleFunc("POST "+PathTrustedActionsRunApprove, h.handleAccessExecutionApprove)
	h.mux.HandleFunc("POST "+PathTrustedActionsRunReject, h.handleAccessExecutionReject)
}

func (h *AccessHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !ensureAuthenticatedIAM(w, r) {
		return
	}
	start := time.Now()
	rw := &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}
	h.mux.ServeHTTP(rw, r)

	cluster := h.resolveAccessHTTPMetricsCluster(rw)
	if cluster == "" {
		cluster = "unknown"
	}
	metrics.EmitAccessHTTPRequest(cluster, r.Method, r.URL.Path, rw.statusCode, time.Since(start).Milliseconds())
}

func (h *AccessHandler) accessDeploymentMetricsCluster() string {
	if h.cfg != nil && h.cfg.DeploymentName != "" {
		return h.cfg.DeploymentName
	}
	return ""
}

func setAccessMetricsDeployment(w http.ResponseWriter, h *AccessHandler) {
	setAccessMetricsCluster(w, h.accessDeploymentMetricsCluster())
}

func (h *AccessHandler) resolveAccessHTTPMetricsCluster(rw *responseWriter) string {
	if rw.metricsCluster != "" {
		return rw.metricsCluster
	}
	return h.accessDeploymentMetricsCluster()
}

type sessionStartRequest struct {
	DeploymentName string `json:"deployment_name"`
	Target         string `json:"target"`
	Reason         string `json:"reason"`
	TimeoutHours   int    `json:"timeout_hours,omitempty"`
}

type sessionStartResponse struct {
	SessionID string              `json:"session_id"`
	Status    store.SessionStatus `json:"status"`
	Target    string              `json:"target"`
	TaskArn   string              `json:"task_arn,omitempty"`
	Deadline  string              `json:"deadline"`
	Region    string              `json:"region,omitempty"`
}

func (h *AccessHandler) sessionDurationFromRequest(timeoutHours int) (time.Duration, error) {
	maxHours := h.cfg.SessionMaxDurationHours
	if maxHours <= 0 {
		maxHours = 4
	}
	if timeoutHours <= 0 {
		return time.Duration(maxHours) * time.Hour, nil
	}
	if timeoutHours > maxHours {
		return 0, fmt.Errorf("timeout_hours must be between 1 and %d", maxHours)
	}
	return time.Duration(timeoutHours) * time.Hour, nil
}

// handleSessionStart creates a session row and provisions the boundary ECS task (RunTask).
// Join only attaches via ECS Exec to an already-active session with a task.
func (h *AccessHandler) handleSessionStart(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	operatorARN := authenticatedCallerARN(r)

	username, _, err := ExtractSREIdentity(operatorARN)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_identity", fmt.Sprintf("cannot extract SRE identity: %v", err))
		return
	}

	var req sessionStartRequest
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}

	if req.Target == "" {
		writeError(w, http.StatusBadRequest, "missing_target", "target is required")
		return
	}

	reasonValue, err := reason.Require(req.Reason)
	if err != nil {
		code := "missing_reason"
		if strings.TrimSpace(req.Reason) != "" {
			code = "invalid_reason"
		}
		writeError(w, http.StatusBadRequest, code, err.Error())
		return
	}
	req.Reason = reasonValue

	// Look up target from SSM (target registry) for VPC/subnet/task definition info
	target, err := h.targetStore.Get(ctx, req.Target)
	if err != nil {
		h.logger.Error("failed to get target", "target", req.Target, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to look up target")
		return
	}
	if target == nil {
		writeError(w, http.StatusNotFound, "target_not_found", fmt.Sprintf("target %q not found", req.Target))
		return
	}
	setAccessMetricsCluster(w, req.Target)

	sessionDuration, err := h.sessionDurationFromRequest(req.TimeoutHours)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_timeout", err.Error())
		return
	}

	now := time.Now()
	deadline := now.Add(sessionDuration)
	sessionID := uuid.New().String()

	accountID := authenticatedAccountID(r)
	session := &store.Session{
		SessionID:      sessionID,
		Operator:       username,
		SignerARN:      operatorARN,
		AccountID:      accountID,
		TargetCluster:  req.Target,
		Region:         target.Region,
		Status:         store.SessionStatusCreating,
		CreatedAt:      now.Format(time.RFC3339Nano),
		Deadline:       deadline.Format(time.RFC3339Nano),
		VpcId:          target.VpcId,
		DeploymentName: req.DeploymentName,
		Reason:         reasonValue,
	}

	if err := h.sessionStore.Put(ctx, session); err != nil {
		h.logger.Error("failed to create session", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to create session")
		return
	}

	if err := h.ensureBoundaryTask(ctx, session); err != nil {
		h.logger.Error("failed to provision boundary on session start", "session_id", sessionID, "error", err)
		code := "ecs_error"
		msg := "failed to start boundary container"
		status := http.StatusBadGateway
		if strings.Contains(err.Error(), "updating session") {
			code = "session_update_error"
			msg = "boundary task started but session state update failed"
			status = http.StatusInternalServerError
		}
		writeError(w, status, code, msg)
		return
	}

	h.recordAccessAudit(r, http.StatusOK, "session_start", sessionID, reasonValue, req.Target,
		withAccessAuditPath(sessionAuditPath("start")))

	writeJSON(w, http.StatusOK, sessionStartResponse{
		SessionID: sessionID,
		Status:    session.Status,
		Target:    req.Target,
		TaskArn:   session.TaskArn,
		Deadline:  session.Deadline,
		Region:    session.Region,
	})
}

func (h *AccessHandler) ensureBoundaryTask(ctx context.Context, session *store.Session) error {
	if session.TaskArn != "" {
		return nil
	}
	if h.ecsClient == nil {
		return fmt.Errorf("ecs client not configured")
	}

	target, err := h.targetStore.Get(ctx, session.TargetCluster)
	if err != nil {
		return fmt.Errorf("looking up target %q: %w", session.TargetCluster, err)
	}
	if target == nil {
		return fmt.Errorf("target %q not found", session.TargetCluster)
	}

	ecs, err := h.ecsForTarget(ctx, target)
	if err != nil {
		return err
	}

	subnets := splitCSV(target.SubnetIds)
	taskOutput, err := ecs.RunTask(ctx, &RunTaskInput{
		Cluster:        target.EcsClusterArn,
		TaskDefinition: target.TaskDefinitionArn,
		Subnets:        subnets,
		SecurityGroup:  target.SecurityGroupId,
		Environment: map[string]string{
			"ZOA_API_URL":                      target.FunctionUrl,
			"ZOA_TARGET":                       session.TargetCluster,
			"ZOA_DEPLOYMENT":                   session.DeploymentName,
			"ZOA_TARGET_TYPE":                  strings.ToLower(target.TargetType),
			"ZOA_SESSION_ID":                   session.SessionID,
			"ZOA_OPERATOR":                     session.Operator,
			"ZOA_SESSION_DEADLINE":             session.Deadline,
			"ZOA_SESSION_IDLE_TIMEOUT_SECONDS": fmt.Sprintf("%d", h.cfg.SessionIdleTimeoutSeconds),
			"ZOA_REASON":                       session.Reason,
		},
		Tags: map[string]string{
			"Component":  "zoa",
			"function":   "zoa",
			"sre":        session.Operator,
			"sessionId":  session.SessionID,
			"deployment": session.DeploymentName,
			"target":     session.TargetCluster,
		},
	})
	if err != nil {
		_ = h.sessionStore.UpdateStatus(ctx, session.SessionID, session.Status, store.SessionStatusFailed,
			map[string]interface{}{"stopReason": store.StopReasonProvisionFailed})
		return fmt.Errorf("starting boundary task: %w", err)
	}

	from := session.Status
	if from == "" {
		from = store.SessionStatusCreating
	}
	if err := h.sessionStore.UpdateStatus(ctx, session.SessionID, from, store.SessionStatusActive,
		map[string]interface{}{
			"taskArn":    taskOutput.TaskArn,
			"taskId":     taskOutput.TaskID,
			"ecsCluster": target.EcsClusterArn,
			"deadline":   session.Deadline,
		}); err != nil {
		return fmt.Errorf("updating session after RunTask: %w", err)
	}

	session.Status = store.SessionStatusActive
	session.TaskArn = taskOutput.TaskArn
	session.TaskID = taskOutput.TaskID
	session.EcsCluster = target.EcsClusterArn
	return nil
}

func (h *AccessHandler) handleSessionList(w http.ResponseWriter, r *http.Request) {
	setAccessMetricsDeployment(w, h)
	ctx := r.Context()
	q := r.URL.Query()
	operatorARN := authenticatedCallerARN(r)

	filter := &store.SessionFilter{}
	if v := q.Get("status"); v != "" {
		s := store.SessionStatus(v)
		filter.Status = &s
	}
	if v := q.Get("target"); v != "" {
		filter.Target = &v
	}

	opPtr, ok := applyAccessMineOperatorFilter(w, q, operatorARN)
	if !ok {
		return
	}
	filter.Operator = opPtr

	// Time filters — same as `zoa action history` (since/until with flexible formats).
	if v := q.Get("since"); v != "" {
		if t, err := parseTimeValue(v); err == nil {
			filter.Since = &t
		}
	}
	if v := q.Get("until"); v != "" {
		if t, err := parseUntilTimeValue(v); err == nil {
			filter.Before = &t
		}
	}

	limit := 50
	if v := q.Get("limit"); v != "" {
		if n, err := fmt.Sscanf(v, "%d", &limit); n == 1 && err == nil {
			if limit > 200 {
				limit = 200
			}
		}
	}
	filter.Limit = limit

	// Use ListAll (date-bucket-index) — same as `zoa action history`. CLI defaults to
	// --since 24h to keep queries bounded.
	sessions, err := h.sessionStore.ListAll(ctx, filter)
	if err != nil {
		h.logger.Error("failed to list sessions", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to list sessions")
		return
	}

	// Audit cross-operator queries (session history) but not self-service list (mine=true).
	if listQueryFleetView(q) {
		h.recordAccessAudit(r, http.StatusOK, "session_history", "", "", q.Get("target"),
			withAccessAuditPath(V0Prefix+"/sessions"))
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{"items": sessions, "count": len(sessions)})
}

func (h *AccessHandler) handleSessionGet(w http.ResponseWriter, r *http.Request) {
	setAccessMetricsDeployment(w, h)
	ctx := r.Context()
	sessionID := r.PathValue("id")
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "session id is required")
		return
	}

	session, err := h.sessionStore.Get(ctx, sessionID)
	if err != nil {
		h.logger.Error("failed to get session", "session_id", sessionID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to get session")
		return
	}
	if session == nil {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}

	writeJSON(w, http.StatusOK, session)
}

func (h *AccessHandler) handleSessionTerminate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sessionID := r.PathValue("id")
	operatorARN := authenticatedCallerARN(r)

	username, _, err := ExtractSREIdentity(operatorARN)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_identity", "cannot extract SRE identity")
		return
	}

	session, err := h.sessionStore.Get(ctx, sessionID)
	if err != nil {
		h.logger.Error("failed to get session", "session_id", sessionID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to get session")
		return
	}
	if session == nil {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	setAccessMetricsCluster(w, session.TargetCluster)

	if session.Operator != username {
		writeError(w, http.StatusForbidden, "forbidden", "only the session owner can terminate it")
		return
	}

	switch session.Status {
	case store.SessionStatusActive, store.SessionStatusCreating:
	default:
		writeError(w, http.StatusConflict, "invalid_status", fmt.Sprintf("session is %s, cannot terminate", session.Status))
		return
	}

	if session.TaskArn != "" {
		target, tErr := h.targetForSession(ctx, session)
		if tErr != nil {
			h.logger.Error("cannot stop session: target lookup failed", "session_id", sessionID, "error", tErr)
			writeError(w, http.StatusInternalServerError, "internal_error", "failed to resolve session target")
			return
		}
		ecs, eErr := h.ecsForTarget(ctx, target)
		if eErr != nil {
			h.logger.Error("cannot stop session: ECS client", "session_id", sessionID, "error", eErr)
			writeError(w, http.StatusServiceUnavailable, "task_terminate_failed", "cannot terminate boundary task")
			return
		}
		if err := ecs.StopTask(ctx, &StopTaskInput{
			Cluster: session.EcsCluster,
			TaskArn: session.TaskArn,
			Reason:  string(store.StopReasonOperatorStop),
		}); err != nil {
			h.logger.Error("failed to stop ECS task", "session_id", sessionID, "task_arn", session.TaskArn, "error", err)
			writeError(w, http.StatusBadGateway, "task_terminate_failed", "failed to terminate boundary ECS task; session is still active")
			return
		}
	}

	err = h.sessionStore.UpdateStatus(ctx, sessionID, session.Status, store.SessionStatusTerminated,
		map[string]interface{}{"stopReason": store.StopReasonOperatorStop})
	if err != nil {
		h.logger.Error("failed to update session status", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to update session")
		return
	}

	h.recordAccessAudit(r, http.StatusOK, "session_terminate", sessionID, session.Reason, session.TargetCluster,
		withAccessAuditPath(sessionAuditPath("terminate")))

	writeJSON(w, http.StatusOK, map[string]string{"status": "terminated", "session_id": sessionID})
}

type sessionJoinResponse struct {
	SessionID       string                    `json:"session_id"`
	Cluster         string                    `json:"cluster"`
	TaskArn         string                    `json:"task_arn"`
	Region          string                    `json:"region"`
	ContainerName   string                    `json:"container_name"`
	ExecCommand     string                    `json:"exec_command"`
	ExecCredentials *execcreds.APICredentials `json:"exec_credentials"`
	Deadline        string                    `json:"deadline,omitempty"`
}

func (h *AccessHandler) handleSessionJoin(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sessionID := r.PathValue("id")
	operatorARN := authenticatedCallerARN(r)

	username, _, err := ExtractSREIdentity(operatorARN)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_identity", "cannot extract SRE identity")
		return
	}

	session, err := h.sessionStore.Get(ctx, sessionID)
	if err != nil {
		h.logger.Error("failed to get session", "session_id", sessionID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to get session")
		return
	}
	if session == nil {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	setAccessMetricsCluster(w, session.TargetCluster)

	if session.Operator != username {
		writeError(w, http.StatusForbidden, "forbidden", "only the session owner can join")
		return
	}

	if session.Status != store.SessionStatusActive {
		writeError(w, http.StatusConflict, "invalid_status", fmt.Sprintf("session is %s, not active", session.Status))
		return
	}
	if session.TaskArn == "" {
		writeError(w, http.StatusConflict, "session_not_ready", "boundary task is not provisioned; session start must succeed before join")
		return
	}

	if h.execVendor == nil {
		h.logger.Error("exec credential vendor not configured")
		writeError(w, http.StatusInternalServerError, "internal_error", "exec credentials not configured")
		return
	}

	target, tErr := h.targetForSession(ctx, session)
	if tErr != nil {
		h.logger.Error("failed to resolve target for exec", "session_id", sessionID, "error", tErr)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to resolve session target")
		return
	}
	execRoleARN := h.execScopedRoleARN(target)
	if execRoleARN == "" {
		h.logger.Error("exec scoped role ARN not configured")
		writeError(w, http.StatusInternalServerError, "internal_error", "exec credentials not configured")
		return
	}

	execCreds, err := h.execVendor.VendForTask(ctx, execRoleARN, username, session.EcsCluster, session.TaskArn, h.cfg.KMSKeyARN)
	if err != nil {
		h.logger.Error("failed to vend exec credentials", "session_id", sessionID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to vend exec credentials")
		return
	}

	h.recordAccessAudit(r, http.StatusOK, "session_join", sessionID, session.Reason, session.TargetCluster,
		withAccessAuditPath(sessionAuditPath("join")))

	writeJSON(w, http.StatusOK, sessionJoinResponse{
		SessionID:       sessionID,
		Cluster:         session.EcsCluster,
		TaskArn:         session.TaskArn,
		Region:          session.Region,
		ContainerName:   "zoa-boundary",
		ExecCommand:     h.cfg.BoundaryECSExecCommand,
		ExecCredentials: execCreds,
		Deadline:        session.Deadline,
	})
}

type sessionExecAttachedRequest struct {
	ExecSessionID string `json:"exec_session_id"`
}

func (h *AccessHandler) handleSessionExecAttached(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sessionID := r.PathValue("id")
	operatorARN := authenticatedCallerARN(r)

	username, _, err := ExtractSREIdentity(operatorARN)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_identity", "cannot extract SRE identity")
		return
	}

	var req sessionExecAttachedRequest
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	if err := boundaryexec.ValidateExecSessionID(req.ExecSessionID); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_exec_session_id", err.Error())
		return
	}

	session, err := h.sessionStore.Get(ctx, sessionID)
	if err != nil {
		h.logger.Error("failed to get session", "session_id", sessionID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to get session")
		return
	}
	if session == nil {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	setAccessMetricsCluster(w, session.TargetCluster)
	if session.Operator != username {
		writeError(w, http.StatusForbidden, "forbidden", "only the session owner can attach exec sessions")
		return
	}
	if session.Status != store.SessionStatusActive {
		writeError(w, http.StatusConflict, "invalid_status", fmt.Sprintf("session is %s, not active", session.Status))
		return
	}

	if err := h.sessionStore.RecordExecSession(ctx, sessionID, username, req.ExecSessionID); err != nil {
		h.logger.Error("failed to record exec session", "session_id", sessionID, "operator", username, "error", err)
		var condFail *types.ConditionalCheckFailedException
		if errors.As(err, &condFail) {
			writeError(w, http.StatusConflict, "exec_session_not_recorded",
				fmt.Sprintf("session row rejected update (status or operator mismatch): %v", err))
			return
		}
		writeError(w, http.StatusInternalServerError, "exec_session_not_recorded",
			fmt.Sprintf("failed to record exec session: %v", err))
		return
	}

	h.recordAccessAudit(r, http.StatusOK, "session_exec_attached", sessionID, session.Reason, session.TargetCluster,
		withAccessAuditPath(sessionAuditPath("exec-attached")))

	writeJSON(w, http.StatusOK, map[string]string{
		"status":          "ok",
		"exec_session_id": boundaryexec.LogStreamName(req.ExecSessionID),
	})
}

func (h *AccessHandler) handleTargetList(w http.ResponseWriter, r *http.Request) {
	setAccessMetricsDeployment(w, h)
	ctx := r.Context()

	targets, err := h.targetStore.List(ctx)
	if err != nil {
		h.logger.Error("failed to list targets", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to list targets")
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{"items": targets, "count": len(targets)})
}

type accessAuditOpts struct {
	auditPath string
}

type AccessAuditOption func(*accessAuditOpts)

func withAccessAuditPath(path string) AccessAuditOption {
	return func(o *accessAuditOpts) { o.auditPath = path }
}

func (h *AccessHandler) recordAccessAudit(r *http.Request, statusCode int, action, sessionID, reasonValue, targetCluster string, opts ...AccessAuditOption) {
	if h.auditStore == nil {
		return
	}
	var o accessAuditOpts
	for _, opt := range opts {
		opt(&o)
	}
	signerARN := authenticatedCallerARN(r)
	operator := signerARN
	auditSessionID := sessionID
	boundaryTaskRole := ""
	if h.cfg != nil {
		boundaryTaskRole = BoundaryTaskRoleName(h.cfg.TargetCluster)
	}
	if result, err := ResolveIdentity(r.Context(), signerARN, boundaryTaskRole, h.sessionStore); err == nil {
		operator = result.Operator
		if result.SessionID != "" {
			auditSessionID = result.SessionID
		}
	} else if username, _, err := ExtractSREIdentity(signerARN); err == nil {
		operator = username
	}
	accountID := authenticatedAccountID(r)
	auditPath := r.URL.Path
	if o.auditPath != "" {
		auditPath = o.auditPath
	}
	entry := &store.AuditEntry{
		AccountID:     accountID,
		Timestamp:     time.Now().Format(time.RFC3339Nano),
		Method:        r.Method,
		Path:          auditPath,
		StatusCode:    statusCode,
		Operator:      operator,
		SignerARN:     signerARN,
		SessionID:     auditSessionID,
		Action:        action,
		TargetCluster: targetCluster,
		SourceIP:      r.Header.Get("X-Source-IP"),
		RequestID:     r.Header.Get("X-Request-ID"),
		UserAgent:     r.Header.Get("User-Agent"),
		ExecutionID:   sessionID,
		Reason:        reasonValue,
	}
	if err := h.auditStore.Record(r.Context(), entry); err != nil {
		h.logger.Error("failed to record audit entry", "error", err)
	}
}

func (h *AccessHandler) ecsForTarget(ctx context.Context, target *store.Target) (ECSAPI, error) {
	if h.ecsFactory != nil {
		return h.ecsFactory(ctx, target)
	}
	if h.ecsClient == nil {
		return nil, fmt.Errorf("ecs client not configured")
	}
	return h.ecsClient, nil
}

func (h *AccessHandler) execScopedRoleARN(target *store.Target) string {
	if target != nil && target.AccountId != "" && target.TargetID != "" {
		return targetroles.ExecScopedRoleARN(target.AccountId, target.TargetID)
	}
	if h.cfg != nil && h.cfg.ExecScopedRoleARN != "" {
		return h.cfg.ExecScopedRoleARN
	}
	return ""
}

func (h *AccessHandler) targetForSession(ctx context.Context, session *store.Session) (*store.Target, error) {
	if session == nil || session.TargetCluster == "" {
		return nil, fmt.Errorf("session has no target")
	}
	target, err := h.targetStore.Get(ctx, session.TargetCluster)
	if err != nil {
		return nil, fmt.Errorf("looking up target %q: %w", session.TargetCluster, err)
	}
	if target == nil {
		return nil, fmt.Errorf("target %q not found", session.TargetCluster)
	}
	return target, nil
}

func splitCSV(s string) []string {
	if s == "" {
		return nil
	}
	var result []string
	for _, part := range splitString(s, ',') {
		trimmed := trimSpace(part)
		if trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func splitString(s string, sep byte) []string {
	var result []string
	start := 0
	for i := range len(s) {
		if s[i] == sep {
			result = append(result, s[start:i])
			start = i + 1
		}
	}
	result = append(result, s[start:])
	return result
}

func trimSpace(s string) string {
	start := 0
	end := len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t') {
		end--
	}
	return s[start:end]
}
