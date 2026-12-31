package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/openshift-online/rosa-seaplane-zoa/internal/version"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/approval"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/config"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/executor"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/metrics"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
)

// S3Getter abstracts S3 read operations for testability.
type S3Getter interface {
	GetObject(ctx context.Context, params *s3.GetObjectInput, optFns ...func(*s3.Options)) (*s3.GetObjectOutput, error)
}

type Handler struct {
	cfg             *config.Config
	executionStore  store.ExecutionStore
	sessionStore    store.SessionStore
	breakglassStore store.BreakglassStore
	auditStore      store.AuditStore
	executor        *executor.Executor
	s3Client        S3Getter
	approvalEngine  *approval.Engine
	logger          *slog.Logger
	mux             *http.ServeMux
}

func New(cfg *config.Config, execStore store.ExecutionStore, sessionStore store.SessionStore, breakglassStore store.BreakglassStore, auditStore store.AuditStore, exec *executor.Executor, s3Client S3Getter, logger *slog.Logger) *Handler {
	h := &Handler{
		cfg:             cfg,
		executionStore:  execStore,
		sessionStore:    sessionStore,
		breakglassStore: breakglassStore,
		auditStore:      auditStore,
		executor:        exec,
		s3Client:        s3Client,
		approvalEngine:  newApprovalEngine(cfg, s3Client, logger),
		logger:          logger,
		mux:             http.NewServeMux(),
	}
	h.registerRoutes()
	return h
}

// resolveIdentityResult resolves attribution from the IAM authorizer caller ARN and emits bridge metrics once.
// See docs/platform/identity-bridge.md.
func (h *Handler) resolveIdentityResult(r *http.Request) (*IdentityResult, string) {
	signerARN := authenticatedCallerARN(r)
	if signerARN == "" {
		return nil, ""
	}

	result, err := ResolveIdentity(r.Context(), signerARN, BoundaryTaskRoleName(h.cfg.TargetCluster), h.sessionStore)
	if err != nil {
		h.logger.Warn("identity resolution failed", "signer_arn", signerARN, "error", err)
		return &IdentityResult{Operator: signerARN}, signerARN
	}

	h.emitIdentityBridgeObservability(r, signerARN, result)
	return result, signerARN
}

func (h *Handler) emitIdentityBridgeObservability(r *http.Request, signerARN string, result *IdentityResult) {
	switch result.Outcome {
	case BridgeOutcomeHit, BridgeOutcomeMiss, BridgeOutcomeError, BridgeOutcomeSkipped:
		metrics.EmitIdentityBridgeLookup(h.cfg.TargetCluster, string(result.Outcome))
	}

	switch result.Outcome {
	case BridgeOutcomeMiss, BridgeOutcomeError:
		fields := []any{
			"signer_arn", signerARN,
			"outcome", string(result.Outcome),
			"operator", result.Operator,
			"target_cluster", h.cfg.TargetCluster,
		}
		if requestID := r.Header.Get("X-Request-ID"); requestID != "" {
			fields = append(fields, "request_id", requestID)
		}
		if sessionName, roleName, err := ExtractSREIdentity(signerARN); err == nil && looksLikeECSTaskID(sessionName) {
			fields = append(fields, "task_id", sessionName, "boundary_task_role", roleName)
		}
		h.logger.Warn("identity bridge unresolved: operator set to ecs task id", fields...)
	}
}

// resolveIdentity returns operator, signer_arn, and session_id for audit/executions.
func (h *Handler) resolveIdentity(r *http.Request) (operator, signerARN, sessionID string) {
	result, signerARN := h.resolveIdentityResult(r)
	if result == nil {
		return "", "", ""
	}
	operator = result.Operator
	sessionID = result.SessionID
	if operator == "" {
		operator = signerARN
	}
	return operator, signerARN, sessionID
}

func (h *Handler) registerRoutes() {
	h.mux.HandleFunc("GET "+PathHealth, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	h.mux.HandleFunc("GET "+PathVersion, func(w http.ResponseWriter, _ *http.Request) {
		info := version.Get()
		resp := struct {
			version.Info
			Target string `json:"target"`
		}{
			Info:   info,
			Target: h.cfg.TargetCluster,
		}
		writeJSON(w, http.StatusOK, resp)
	})

	// TA execution
	h.mux.HandleFunc("POST "+PathActionCatalog+"/{action}/run", h.handleActionRunRoute)

	// Execution queries
	h.mux.HandleFunc("GET "+PathActionRuns+"/{id}/output", h.handleActionExecutionOutputRoute)
	h.mux.HandleFunc("GET "+PathActionRuns+"/{id}/logs", h.handleActionExecutionLogsRoute)
	h.mux.HandleFunc("GET "+PathActionRuns+"/{id}", h.handleActionExecutionGetRoute)
	h.mux.HandleFunc("GET "+PathActionRuns, h.handleActionExecutionList)

	// Audit (must register before /{action})
	h.mux.HandleFunc("GET "+PathAudit, h.handleAudit)

	// TA metadata
	h.mux.HandleFunc("GET "+PathActionCatalog+"/{action}", h.handleActionCatalogDescribeRoute)
	h.mux.HandleFunc("GET "+PathActionCatalog, h.handleActionCatalogList)

	// Break-glass (HTTP path /profiles; CLI: breakglass catalog)
	h.mux.HandleFunc("GET "+PathBreakglassCatalog, h.handleListBreakglassProfiles)
	h.mux.HandleFunc("GET "+PathBreakglassCatalog+"/{profile}", h.handleDescribeBreakglassProfile)
	h.mux.HandleFunc("POST "+PathBreakglass+"/{profile}/requests", h.handleCreateBreakglassRequest)
	h.mux.HandleFunc("GET "+PathBreakglassRequests+"/{id}", h.handleGetBreakglassRequest)
	h.mux.HandleFunc("GET "+PathBreakglassRequests, h.handleListBreakglassRequests)
	h.mux.HandleFunc("POST "+PathBreakglassRequests+"/{id}/activate", h.handleActivateBreakglassRequest)
	h.mux.HandleFunc("POST "+PathBreakglassRequestApprove, h.handleBreakglassRequestApprove)
	h.mux.HandleFunc("POST "+PathBreakglassRequestReject, h.handleBreakglassRequestReject)

	h.mux.HandleFunc("POST "+PathTrustedActionsRunApprove, h.handleExecutionApprove)
	h.mux.HandleFunc("POST "+PathTrustedActionsRunReject, h.handleExecutionReject)
	h.mux.HandleFunc("POST "+PathTrustedActionsRunDispatch, h.handleExecutionDispatch)
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !ensureAuthenticatedIAM(w, r) {
		return
	}
	start := time.Now()
	rw := &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}
	h.mux.ServeHTTP(rw, r)

	metrics.EmitHTTPRequest(h.cfg.TargetCluster, r.Method, r.URL.Path, rw.statusCode, time.Since(start).Milliseconds())
}

type responseWriter struct {
	http.ResponseWriter
	statusCode     int
	metricsCluster string // Access EMF Cluster dim: ZOA target id (audit TARGET)
}

// setAccessMetricsCluster tags the in-flight Access HTTP request with a ZOA target id for EMF.
func setAccessMetricsCluster(w http.ResponseWriter, targetCluster string) {
	if targetCluster == "" {
		return
	}
	if rw, ok := w.(*responseWriter); ok {
		rw.metricsCluster = targetCluster
	}
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

func (h *Handler) handleAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := &store.AuditFilter{}

	if v := q.Get("target"); v != "" {
		filter.Target = &v
	}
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
	if v := q.Get("action"); v != "" {
		filter.Action = &v
	}
	if v := q.Get("method"); v != "" {
		filter.Method = &v
	}
	if v := q.Get("operator"); v != "" {
		filter.Operator = &v
	}
	if q.Get("force") == "true" {
		force := true
		filter.Force = &force
	}
	if q.Get("dry_run") == "true" {
		dryRun := true
		filter.DryRun = &dryRun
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

	entries, err := h.auditStore.ListAll(r.Context(), filter)
	if err != nil {
		h.logger.Error("failed to list audit entries", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to list audit entries")
		return
	}

	h.recordAudit(r, http.StatusOK, AuditActionQuery, "")

	writeJSON(w, http.StatusOK, map[string]interface{}{"items": entries, "count": len(entries)})
}

func writeJSON(w http.ResponseWriter, status int, body interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"kind": "Error", "code": code, "reason": message})
}

type auditOpts struct {
	reason                         string
	force                          bool
	dryRun                         bool
	operator, signerARN, sessionID string
	identityResolved               bool
	auditPath                      string
}

type AuditOption func(*auditOpts)

func withReason(reason string) AuditOption {
	return func(o *auditOpts) { o.reason = reason }
}

func withForce(force bool) AuditOption {
	return func(o *auditOpts) { o.force = force }
}

func withDryRun(dryRun bool) AuditOption {
	return func(o *auditOpts) { o.dryRun = dryRun }
}

func withResolvedIdentity(operator, signerARN, sessionID string) AuditOption {
	return func(o *auditOpts) {
		o.operator = operator
		o.signerARN = signerARN
		o.sessionID = sessionID
		o.identityResolved = true
	}
}

func withAuditPath(path string) AuditOption {
	return func(o *auditOpts) { o.auditPath = path }
}

// recordAudit persists an audit entry for the request. Identity is resolved
// via the identity bridge (task UUID → sessions table for boundary callers,
// direct ARN extraction for laptop callers). Both the resolved operator and
// raw SigV4 signer ARN are recorded for forensic completeness.
func (h *Handler) recordAudit(r *http.Request, statusCode int, action, executionID string, opts ...AuditOption) {
	if h.auditStore == nil {
		return
	}
	var o auditOpts
	for _, opt := range opts {
		opt(&o)
	}
	accountID := authenticatedAccountID(r)
	var operator, signerARN, sessionID string
	if o.identityResolved {
		operator, signerARN, sessionID = o.operator, o.signerARN, o.sessionID
	} else {
		operator, signerARN, sessionID = h.resolveIdentity(r)
	}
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
		SessionID:     sessionID,
		Action:        action,
		TargetCluster: h.cfg.TargetCluster,
		SourceIP:      r.Header.Get("X-Source-IP"),
		RequestID:     r.Header.Get("X-Request-ID"),
		UserAgent:     r.Header.Get("User-Agent"),
		ExecutionID:   executionID,
		Reason:        o.reason,
		Force:         o.force,
		DryRun:        o.dryRun,
	}
	if err := h.auditStore.Record(r.Context(), entry); err != nil {
		h.logger.Error("failed to record audit entry", "error", err)
	}
}

// parseTimeValue parses flexible time formats for --since (lower bound):
//   - Duration relative to now: "1h", "24h", "7d", "30m", "300s"
//   - Short date (start of day UTC): "2026-08-25" → 2026-08-25T00:00:00Z
//   - RFC3339 timestamp: "2026-08-25T14:00:00Z"
//
// For durations, the value is subtracted from now (e.g. "1h" = 1 hour ago).
func parseTimeValue(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t, nil
	}
	return parseDuration(s)
}

// parseUntilTimeValue parses flexible time formats for --until (upper bound).
// Same formats as parseTimeValue, but short dates resolve to end-of-day
// (i.e. +24h) following journalctl/Elasticsearch convention:
//   - "2026-08-25" → 2026-08-26T00:00:00Z (includes all of Aug 25th)
//   - RFC3339 and durations behave identically to parseTimeValue
func parseUntilTimeValue(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.Add(24 * time.Hour), nil
	}
	return parseDuration(s)
}

func parseDuration(s string) (time.Time, error) {
	if len(s) < 2 {
		return time.Time{}, fmt.Errorf("invalid time value: %s", s)
	}
	unit := s[len(s)-1]
	numStr := s[:len(s)-1]
	var n int
	if _, err := fmt.Sscanf(numStr, "%d", &n); err != nil {
		return time.Time{}, fmt.Errorf("invalid time value: %s", s)
	}
	var d time.Duration
	switch unit {
	case 's':
		d = time.Duration(n) * time.Second
	case 'm':
		d = time.Duration(n) * time.Minute
	case 'h':
		d = time.Duration(n) * time.Hour
	case 'd':
		d = time.Duration(n) * 24 * time.Hour
	default:
		return time.Time{}, fmt.Errorf("invalid time unit: %c", unit)
	}
	return time.Now().Add(-d), nil
}
