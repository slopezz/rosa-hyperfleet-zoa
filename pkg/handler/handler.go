// Package handler provides the Lambda event router. It owns all event
// dispatch logic, keeping cmd/zoa-lambda/main.go as pure DI wiring.
package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/api"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/config"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/scheduler"
)

// Lambda aggregates all Lambda dependencies and provides the unified event handler.
type Lambda struct {
	cfg           *config.Config
	handler       *api.Handler
	accessHandler *api.AccessHandler
	reconciler    *scheduler.Reconciler
	reaper        *scheduler.Reaper
	logger        *slog.Logger
}

// Deps holds the dependencies injected by main.go.
type Deps struct {
	Cfg           *config.Config
	Handler       *api.Handler
	AccessHandler *api.AccessHandler
	Reconciler    *scheduler.Reconciler
	Reaper        *scheduler.Reaper
	Logger        *slog.Logger
}

func New(d Deps) *Lambda {
	return &Lambda{
		cfg:           d.Cfg,
		handler:       d.Handler,
		accessHandler: d.AccessHandler,
		reconciler:    d.Reconciler,
		reaper:        d.Reaper,
		logger:        d.Logger,
	}
}

// HandleEvent is the Lambda entry point. It routes incoming events based on
// their structure:
//   - "route" present → EventBridge worker schedule (reconciler, gc, reaper)
//   - "detail-type" present → EventBridge scheduled event (worker mode)
//   - "requestContext" present → Function URL / API Gateway HTTP event (api mode)
func (l *Lambda) HandleEvent(ctx context.Context, rawEvent json.RawMessage) (interface{}, error) {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(rawEvent, &probe); err != nil {
		return nil, fmt.Errorf("unmarshaling event: %w", err)
	}

	if _, hasRoute := probe["route"]; hasRoute {
		return l.handleScheduledEvent(ctx, rawEvent)
	}

	// EventBridge Rules (if using full event format with detail-type)
	if _, hasDetailType := probe["detail-type"]; hasDetailType {
		return l.handleScheduledEvent(ctx, rawEvent)
	}

	if _, hasRequestContext := probe["requestContext"]; hasRequestContext {
		return l.handleHTTPEvent(ctx, rawEvent)
	}

	return nil, fmt.Errorf("unrecognized event type")
}

func (l *Lambda) handleHTTPEvent(ctx context.Context, rawEvent json.RawMessage) (*events.APIGatewayV2HTTPResponse, error) {
	// Determine which HTTP handler to use based on mode.
	var httpHandler http.Handler
	if l.cfg != nil && l.cfg.IsAccessMode() && l.accessHandler != nil {
		httpHandler = l.accessHandler
	} else if l.handler != nil {
		httpHandler = l.handler
	} else {
		return &events.APIGatewayV2HTTPResponse{
			StatusCode: http.StatusServiceUnavailable,
			Body:       `{"code":"mode_mismatch","reason":"HTTP events not handled in this mode"}`,
		}, nil
	}

	var event events.APIGatewayV2HTTPRequest
	if err := json.Unmarshal(rawEvent, &event); err != nil {
		return &events.APIGatewayV2HTTPResponse{
			StatusCode: http.StatusBadRequest,
			Body:       `{"code":"invalid_event","reason":"failed to parse HTTP event"}`,
		}, nil
	}

	req, err := httpRequestFromEvent(ctx, &event)
	if err != nil {
		return &events.APIGatewayV2HTTPResponse{
			StatusCode: http.StatusInternalServerError,
			Body:       `{"code":"internal_error","reason":"failed to construct request"}`,
		}, nil
	}

	rw := &responseWriter{headers: make(http.Header)}
	httpHandler.ServeHTTP(rw, req)

	return &events.APIGatewayV2HTTPResponse{
		StatusCode: rw.statusCode,
		Headers:    flattenHeaders(rw.headers),
		Body:       rw.body.String(),
	}, nil
}

func (l *Lambda) handleScheduledEvent(ctx context.Context, rawEvent json.RawMessage) (interface{}, error) {
	if !l.cfg.IsWorkerMode() {
		return map[string]string{"status": "skipped", "reason": "scheduled events only run in worker mode"}, nil
	}

	var event struct {
		Route  string `json:"route"`
		Detail struct {
			Route string `json:"route"`
			Task  string `json:"task"`
		} `json:"detail"`
	}
	if err := json.Unmarshal(rawEvent, &event); err != nil {
		return nil, fmt.Errorf("unmarshaling scheduled event: %w", err)
	}

	route := event.Route
	if route == "" {
		route = event.Detail.Route
	}
	if route == "" {
		route = event.Detail.Task
	}

	deadline := time.Duration(l.cfg.ReconcilerDeadlineSeconds) * time.Second
	ctx, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()

	l.logger.Info("worker scheduled event", "route", route, "deadline_seconds", l.cfg.ReconcilerDeadlineSeconds)

	var runErr error
	switch route {
	case "reconciler", "reconcile":
		runErr = l.reconciler.Run(ctx)
	case "gc", "garbage-collection":
		runErr = l.reconciler.RunGC(ctx)
	case "reaper":
		runErr = l.reaper.Run(ctx)
	default:
		return nil, fmt.Errorf("unknown worker route: %q", route)
	}

	if runErr != nil {
		return nil, fmt.Errorf("worker route %q error: %w", route, runErr)
	}
	return map[string]string{"status": "ok", "route": route}, nil
}

func httpRequestFromEvent(ctx context.Context, event *events.APIGatewayV2HTTPRequest) (*http.Request, error) {
	path := event.RawPath
	if path == "" {
		path = event.RequestContext.HTTP.Path
	}

	// Append query string — Function URL passes it separately from path
	if event.RawQueryString != "" {
		path += "?" + event.RawQueryString
	}

	method := event.RequestContext.HTTP.Method
	body := strings.NewReader(event.Body)

	req, err := http.NewRequestWithContext(ctx, method, path, body)
	if err != nil {
		return nil, err
	}

	for k, v := range event.Headers {
		req.Header.Set(k, v)
	}

	if ip := event.RequestContext.HTTP.SourceIP; ip != "" {
		req.Header.Set("X-Source-IP", ip)
	}
	if ua := event.RequestContext.HTTP.UserAgent; ua != "" && req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", ua)
	}
	if rid := event.RequestContext.RequestID; rid != "" {
		req.Header.Set("X-Request-ID", rid)
	}

	return req, nil
}

func flattenHeaders(h http.Header) map[string]string {
	out := make(map[string]string, len(h))
	for k, v := range h {
		out[k] = strings.Join(v, ",")
	}
	return out
}
