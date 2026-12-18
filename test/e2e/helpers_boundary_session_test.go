//go:build e2e

package e2e

import (
	"fmt"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	"github.com/openshift-online/rosa-seaplane-zoa/internal/cli"
)

// In-boundary exec-script harness (product-neutral). See docs/e2e-testing.md (boundary / break-glass e2e).
//
// Session exec specs (cmd_session_exec_test.go) use a separate Ordered lifecycle and session map.

const (
	defaultBoundaryExecTimeout = "10m"
	// BoundaryHarnessOKMarker is the default success line for generic boundary exec scripts.
	BoundaryHarnessOKMarker = "__ZOA_E2E_BOUNDARY_OK__"
	// BoundaryExecJSONMarkerPrefix prefixes harness lines for zoa action run execution JSON in transcripts.
	BoundaryExecJSONMarkerPrefix = "__ZOA_E2E_EXEC_JSON__:"
)

// boundaryExecJSONLinePrefix returns the marker prefix for a phased exec (empty phase = default run line).
func boundaryExecJSONLinePrefix(phase string) string {
	if phase == "" {
		return BoundaryExecJSONMarkerPrefix
	}
	return BoundaryExecJSONMarkerPrefix + phase + "="
}

type boundarySessionKey struct {
	deployment string
	targetID   string
}

var (
	boundarySessionMu    sync.Mutex
	boundarySessionByKey = make(map[boundarySessionKey]string) // compound session id
)

// boundaryExecScriptPreamble is the standard bash header for in-boundary exec scripts.
func boundaryExecScriptPreamble() string {
	return `set -euo pipefail
command -v jq >/dev/null
`
}

// boundaryShellScript wraps body with preamble and a harness OK marker line.
func boundaryShellScript(body, okMarker string) string {
	if okMarker == "" {
		okMarker = BoundaryHarnessOKMarker
	}
	return boundaryExecScriptPreamble() + body + "\necho " + okMarker + "\n"
}

// ensureBoundarySession starts a boundary session once per (deployment, targetID) on this
// ginkgo worker. Returns newlyStarted=true when this call created the session (no baseline).
func ensureBoundarySession(deployment, targetID, reason string) (compoundID string, newlyStarted bool, err error) {
	key := boundarySessionKey{deployment: deployment, targetID: targetID}
	boundarySessionMu.Lock()
	defer boundarySessionMu.Unlock()
	if id, ok := boundarySessionByKey[key]; ok && id != "" {
		return id, false, nil
	}
	startOut, err := runZoaAccess(
		"session", "start", deployment, targetID,
		"--reason", reason,
		"--no-connect", "-o", "json",
	)
	if err != nil {
		return "", false, fmt.Errorf("session start --no-connect: %w\n%s", err, startOut)
	}
	started, err := parseSessionStartJSON(startOut)
	if err != nil {
		return "", false, fmt.Errorf("parse session start json: %w\n%s", err, startOut)
	}
	if started.SessionID == "" {
		return "", false, fmt.Errorf("empty session_id in start output:\n%s", startOut)
	}
	boundarySessionByKey[key] = started.SessionID
	return started.SessionID, true, nil
}

func joinBoundaryExecScript(compoundID, script, timeout string) (string, error) {
	if timeout == "" {
		timeout = defaultBoundaryExecTimeout
	}
	out, err := runZoaAccess(
		"session", "join", compoundID,
		"--exec-script", script,
		"--exec-script-timeout", timeout,
	)
	return out, err
}

// runInBoundarySession ensures a worker-scoped session and runs one exec-script.
func runInBoundarySession(deployment, targetID, reason, script, timeout string) (transcript string, err error) {
	compound, _, err := ensureBoundarySession(deployment, targetID, reason)
	if err != nil {
		return "", err
	}
	return joinBoundaryExecScript(compound, script, timeout)
}

func terminateBoundarySession(deployment, targetID string) (string, error) {
	key := boundarySessionKey{deployment: deployment, targetID: targetID}
	boundarySessionMu.Lock()
	compoundID := boundarySessionByKey[key]
	delete(boundarySessionByKey, key)
	boundarySessionMu.Unlock()
	if compoundID == "" {
		return "", nil
	}
	return runZoaAccess("session", "terminate", compoundID)
}

func boundarySessionCompoundID(deployment, targetID string) string {
	key := boundarySessionKey{deployment: deployment, targetID: targetID}
	boundarySessionMu.Lock()
	defer boundarySessionMu.Unlock()
	return boundarySessionByKey[key]
}

// startDedicatedBoundarySession starts a new boundary task without reusing the worker-scoped
// session map (second parallel ECS task). Caller must terminate when done.
func startDedicatedBoundarySession(deployment, targetID, reason string) (compoundID string, err error) {
	startOut, err := runZoaAccess(
		"session", "start", deployment, targetID,
		"--reason", reason,
		"--no-connect", "-o", "json",
	)
	if err != nil {
		return "", fmt.Errorf("session start --no-connect: %w\n%s", err, startOut)
	}
	started, err := parseSessionStartJSON(startOut)
	if err != nil {
		return "", fmt.Errorf("parse session start json: %w\n%s", err, startOut)
	}
	if started.SessionID == "" {
		return "", fmt.Errorf("empty session_id in start output:\n%s", startOut)
	}
	return started.SessionID, nil
}

func terminateDedicatedBoundarySession(compoundID string) (string, error) {
	if compoundID == "" {
		return "", nil
	}
	return runZoaAccess("session", "terminate", compoundID)
}

// runDedicatedBoundaryExecScript provisions a new boundary ECS task from the laptop and runs one
// exec-script (session start --exec-script). It never reads or writes boundarySessionByKey — use
// this when the scenario must not reuse the worker-scoped session (e.g. grant_already_active on a
// second task while the shared session from ensureBreakglassBoundarySession stays active).
func runDedicatedBoundaryExecScript(deployment, targetID, reason, script, timeout string) (transcript, compoundID string, err error) {
	if timeout == "" {
		timeout = defaultBoundaryExecTimeout
	}
	workerCompound := boundarySessionCompoundID(deployment, targetID)
	out, err := runZoaAccess(
		"session", "start", deployment, targetID,
		"--reason", reason,
		"--exec-script", script,
		"--exec-script-timeout", timeout,
	)
	if err != nil {
		return out, "", err
	}
	compoundID, parseErr := cli.ParseCompoundSessionIDFromCLIOutput(out)
	if parseErr != nil {
		return out, "", fmt.Errorf("parse compound session id from dedicated start --exec-script: %w\n%s", parseErr, out)
	}
	if workerCompound != "" && compoundID == workerCompound {
		return out, compoundID, fmt.Errorf(
			"dedicated session %q is the worker-scoped session for %s/%s — duplicate-task scenarios must provision a separate ECS task",
			compoundID, deployment, targetID)
	}
	return out, compoundID, nil
}

func terminateAllBoundarySessions() {
	boundarySessionMu.Lock()
	keys := make([]boundarySessionKey, 0, len(boundarySessionByKey))
	for k := range boundarySessionByKey {
		keys = append(keys, k)
	}
	boundarySessionMu.Unlock()
	for _, k := range keys {
		_, _ = terminateBoundarySession(k.deployment, k.targetID)
	}
}

var _ = AfterSuite(terminateAllBoundarySessions)
