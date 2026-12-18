package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/store"
)

func (h *Handler) handleActionExecutionGetRoute(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	h.handleActionExecutionGet(w, r, id)
}

func (h *Handler) handleActionExecutionOutputRoute(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	h.handleActionArtifactDownload(w, r, id, "output")
	rw, ok := w.(*responseWriter)
	statusCode := http.StatusOK
	if ok {
		statusCode = rw.statusCode
	}
	h.recordAudit(r, statusCode, AuditActionRunOutput, id)
}

func (h *Handler) handleActionExecutionLogsRoute(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	h.handleActionArtifactDownload(w, r, id, "logs")
	rw, ok := w.(*responseWriter)
	statusCode := http.StatusOK
	if ok {
		statusCode = rw.statusCode
	}
	h.recordAudit(r, statusCode, AuditActionRunLogs, id)
}

func (h *Handler) handleActionExecutionGet(w http.ResponseWriter, r *http.Request, id string) {
	ctx := r.Context()
	exec, err := h.executionStore.Get(ctx, id)
	if err != nil {
		h.logger.Error("failed to get execution", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to get execution")
		return
	}
	if exec == nil {
		writeError(w, http.StatusNotFound, "not_found", "execution not found")
		return
	}

	h.recordAudit(r, http.StatusOK, AuditActionRunGet, id)

	type enrichedExecution struct {
		*store.Execution
		DurationMs *int64          `json:"duration_ms"`
		Output     json.RawMessage `json:"output,omitempty"`
		Logs       string          `json:"logs,omitempty"`
	}
	resp := enrichedExecution{Execution: exec}

	if exec.Status.IsTerminal() {
		d := exec.DurationMs
		resp.DurationMs = &d
	}

	include := r.URL.Query().Get("include")
	if include != "" && exec.Status.IsTerminal() {
		includes := parseExecutionIncludes(include)
		if includes["output"] {
			const maxInlineBytes = 10 << 20 // 10 MB
			if exec.OutputFormat == "tar.gz" || (exec.OutputBytes > 0 && exec.OutputBytes > maxInlineBytes) {
				hint := json.RawMessage(`"use 'zoa action download' for large or binary artifacts"`)
				resp.Output = hint
			} else {
				data, _ := h.fetchExecutionArtifact(ctx, id, "output")
				if len(data) > 0 && json.Valid(data) {
					resp.Output = json.RawMessage(data)
				} else if len(data) > 0 {
					quoted, _ := json.Marshal(string(data))
					resp.Output = json.RawMessage(quoted)
				}
			}
		}
		if includes["logs"] {
			data, _ := h.fetchExecutionArtifact(ctx, id, "logs")
			resp.Logs = string(data)
		}
	}

	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleActionExecutionList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := &store.ListFilter{}

	if v := q.Get("target"); v != "" {
		filter.Target = &v
	}
	if v := q.Get("status"); v != "" {
		s := store.Status(v)
		filter.Status = &s
	}
	if v := q.Get("execution_mode"); v != "" {
		filter.ExecutionMode = &v
	}
	if v := q.Get("action"); v != "" {
		filter.Action = &v
	}
	if v := q.Get("type"); v != "" {
		filter.Type = &v
	}
	if v := q.Get("scope"); v != "" {
		filter.Scope = &v
	}
	operator, _, _ := h.resolveIdentity(r)
	opPtr, ok := applyAPIMineOperatorFilter(w, q, operator)
	if !ok {
		return
	}
	filter.Operator = opPtr

	if q.Get("dry_run") == "true" {
		dryRun := true
		filter.DryRun = &dryRun
	}
	if q.Get("force") == "true" {
		force := true
		filter.Force = &force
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

	limit := 50
	if v := q.Get("limit"); v != "" {
		if n, err := fmt.Sscanf(v, "%d", &limit); n == 1 && err == nil {
			if limit > 100 {
				limit = 100
			}
		}
	}
	filter.Limit = limit

	executions, err := h.executionStore.ListAll(r.Context(), limit, filter)
	if err != nil {
		h.logger.Error("failed to list executions", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to list executions")
		return
	}

	if listQueryFleetView(q) {
		h.recordAudit(r, http.StatusOK, AuditActionRunsList, "")
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{"items": executions, "count": len(executions), "next_token": nil})
}

func (h *Handler) fetchExecutionArtifact(ctx context.Context, id, artifact string) ([]byte, error) {
	if h.s3Client == nil {
		return nil, fmt.Errorf("s3 client not configured")
	}

	var key string
	switch artifact {
	case "output":
		key = fmt.Sprintf("executions/%s/output.json", id)
	case "logs":
		key = fmt.Sprintf("executions/%s/execution.log", id)
	default:
		return nil, fmt.Errorf("unknown artifact: %s", artifact)
	}

	out, err := h.s3Client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(h.cfg.ArtifactBucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, err
	}
	defer out.Body.Close()
	return io.ReadAll(out.Body)
}

func parseExecutionIncludes(include string) map[string]bool {
	result := make(map[string]bool)
	for _, part := range strings.Split(include, ",") {
		result[strings.TrimSpace(part)] = true
	}
	return result
}
