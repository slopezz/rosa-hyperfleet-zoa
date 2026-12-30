//go:build e2e

// Break-glass e2e domain layer: session entry (baseline), exec-scripts, transcript
// parsing, conformance/skip against live profiles, and __ZOA_E2E_BG_* markers.
//
// Uses helpers_boundary_session_test.go for Access session start/join and
// boundaryShellScript. See docs/e2e-testing.md (Break-glass e2e).

package e2e

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/openshift-online/rosa-seaplane-zoa/pkg/breakglass"
)

const (
	breakglassExecOKMarker      = "__ZOA_E2E_BG_OK__"
	breakglassExecSkipMarker    = "__ZOA_E2E_BG_SKIP__"
	breakglassExecPollMarker    = "__ZOA_E2E_BG_POLL__"
	breakglassExecJSONPrefix    = "__ZOA_E2E_BG_JSON__:"
	breakglassExecRequestPrefix = "__ZOA_E2E_BG_REQUEST__:"

	// Peer-target session-flow poll: RC and MC workers run in parallel; wait for peer grants before activate-deny.
	breakglassPeerGrantPollSleepSec        = 15
	breakglassPeerGrantPollAttemptsDefault = 40  // 40 × 15s = 10m
	breakglassPeerGrantPollJoinSlackSec    = 120 // exec-script headroom beyond sleep budget (prompt, history, activate probe)
)

var liveProfileSetCache sync.Map // key: targetType|apiURL → map[string]bool

// skipUnlessLiveProfile skips when the deployed Lambda does not register the profile yet.
// Conformance still requires a bg_* file once the profile is live; skip avoids failing
// full suite when pkg/breakglass is ahead of the promoted image.
func skipUnlessLiveProfile(tgt target, profile string) {
	if !liveProfileSet(tgt)[profile] {
		ginkgo.Skip(fmt.Sprintf(
			"break-glass profile %q is not on %s — deployed Lambda may lag pkg/breakglass catalog",
			profile, tgt.Name))
	}
}

func liveProfileSet(tgt target) map[string]bool {
	key := tgt.TargetType + "|" + tgt.APIURL
	if cached, ok := liveProfileSetCache.Load(key); ok {
		return cached.(map[string]bool)
	}
	set := make(map[string]bool)
	for _, name := range liveProfileNames(tgt) {
		set[name] = true
	}
	liveProfileSetCache.Store(key, set)
	return set
}

// expectedProfilesForTargetType returns profile names from pkg/breakglass for a target type.
func expectedProfilesForTargetType(targetType string) []string {
	breakglass.SetTargetType(targetType)
	defer breakglass.SetTargetType("")
	list := breakglass.List()
	names := make([]string, 0, len(list))
	for _, m := range list {
		names = append(names, m.Name)
	}
	sort.Strings(names)
	return names
}

// expectLiveProfilesInCatalog asserts every live profile is declared in pkg/breakglass for this target.
func expectLiveProfilesInCatalog(tgt target, live []string) {
	catalog := expectedProfilesForTargetType(tgt.TargetType)
	for _, name := range live {
		Expect(catalog).To(ContainElement(name),
			"live profile %q on %s is not in pkg/breakglass TargetTypes for %q — "+
				"server may be ahead of the zoa source revision under test",
			name, tgt.Name, tgt.TargetType)
	}
}

func liveProfileNames(tgt target) []string {
	out, err := runZoa(tgt, "breakglass", "catalog", "-o", "json")
	ExpectWithOffset(1, err).NotTo(HaveOccurred(), out)
	jsonStr := extractJSON(out)
	var list struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	ExpectWithOffset(1, json.Unmarshal([]byte(jsonStr), &list)).To(Succeed(), out)
	names := make([]string, 0, len(list.Items))
	for _, item := range list.Items {
		if item.Name != "" {
			names = append(names, item.Name)
		}
	}
	return names
}

var breakglassBaselineDone sync.Map // boundarySessionKey → struct{}; once per worker+target per suite run

// ensureBreakglassBoundarySession starts or reuses the worker-scoped boundary session and
// runs the fail-closed kubectl baseline once per (deployment, targetID) per suite run.
// sessionNewlyStarted is true when this call created the boundary session (audited session_start).
func ensureBreakglassBoundarySession(deployment, targetID, reason string) (compoundID string, sessionNewlyStarted bool, err error) {
	key := boundarySessionKey{deployment: deployment, targetID: targetID}
	compound, newlyStarted, err := ensureBoundarySession(deployment, targetID, reason)
	if err != nil {
		return "", false, err
	}
	if _, loaded := breakglassBaselineDone.Load(key); loaded {
		return compound, newlyStarted, nil
	}
	baselineOut, err := joinBoundaryExecScript(compound, breakglassBaselineExecScript(), "5m")
	if err != nil {
		return compound, newlyStarted, fmt.Errorf("break-glass fail-closed baseline: %w\n%s", err, baselineOut)
	}
	if !strings.Contains(baselineOut, breakglassExecOKMarker) {
		return compound, newlyStarted, fmt.Errorf("break-glass baseline marker missing:\n%s", baselineOut)
	}
	breakglassBaselineDone.Store(key, struct{}{})
	return compound, newlyStarted, nil
}

// execBreakglassInBoundary runs a break-glass exec-script in the worker-scoped session only.
// Ordered flows that need a second ECS task must use runDedicatedBoundaryExecScript instead.
func execBreakglassInBoundary(deployment, targetID, script, timeout string) string {
	if timeout == "" {
		timeout = defaultBoundaryExecTimeout
	}
	compound, _, err := ensureBreakglassBoundarySession(deployment, targetID, reasonValue)
	Expect(err).NotTo(HaveOccurred())
	out, err := joinBoundaryExecScript(compound, script, timeout)
	Expect(err).NotTo(HaveOccurred(), out)
	assertBreakglassExecOK(out)
	return out
}

func breakglassFailClosedBody() string {
	return `
if kubectl auth can-i get pods -n argocd 2>/dev/null | grep -qx yes; then
  echo "expected no effective kube RBAC before break-glass activate" >&2
  exit 1
fi
if aws sts get-caller-identity --query Arn --output text 2>/dev/null | grep -Fq 'zoa-bg-'; then
  echo "expected no break-glass AWS identity before activate" >&2
  exit 1
fi
`
}

func breakglassBaselineExecScript() string {
	return breakglassShellScript(breakglassFailClosedBody(), breakglassExecOKMarker)
}

func breakglassProfileExecScript(profile, reason, body string) string {
	return breakglassShellScript(
		breakglassRequestActivate(profile, reason)+body,
		breakglassExecOKMarker,
	)
}

func breakglassShellScript(body, okMarker string) string {
	if okMarker == "" {
		okMarker = breakglassExecOKMarker
	}
	return boundaryShellScript(body, okMarker)
}

func breakglassRequestActivate(profile, reason string) string {
	return fmt.Sprintf(`
req_id=""
req_outcome=created
if req_json=$(zoa breakglass request %s --reason %q --wait-approval --wait-timeout 60s --wait-poll-interval 5s -o json 2>/tmp/bg-req.err); then
  req_id=$(echo "$req_json" | jq -er '.id')
  approval=$(echo "$req_json" | jq -er '.approval')
  if [ "$approval" != "approved" ]; then
    echo "expected approval approved got $approval" >&2
    exit 1
  fi
else
  if ! grep -Eiq 'grant_already_active|activate with: zoa breakglass activate' /tmp/bg-req.err; then
    cat /tmp/bg-req.err >&2
    exit 1
  fi
  req_outcome=reused
  req_id=$(grep -Eo '[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}' /tmp/bg-req.err | head -1)
  test -n "$req_id"
fi
zoa breakglass activate "$req_id" -o json >/dev/null
echo "%s%s=$req_outcome"
req_json=$(zoa breakglass get "$req_id" -o json)
echo "%s%s=$(echo "$req_json" | jq -c '{request_id:.id,profile:.profile}')"
`, profile, reason, breakglassExecRequestPrefix, profile, breakglassExecJSONPrefix, profile)
}

// breakglassRequestThenGetWaitScript matches docs/break-glass/README.md: plain request (no --wait-approval),
// then get <id> --wait-approval for peer polling, then human get — no activate.
// On grant_already_active / 409, reuse the existing grant id and still run get --wait-approval (reruns).
func breakglassRequestThenGetWaitScript(profile, reason string) string {
	body := fmt.Sprintf(`
wait_out=$(mktemp)
req_err=$(mktemp)
trap 'rm -f "$wait_out" "$req_err"' EXIT
req_id=""
if req_json=$(zoa breakglass request %s --reason %q -o json 2>"$req_err"); then
  req_id=$(echo "$req_json" | jq -er '.id')
else
  if ! grep -Eiq 'grant_already_active|activate with: zoa breakglass activate|HTTP 409' "$req_err"; then
    cat "$req_err" >&2
    exit 1
  fi
  req_id=$(grep -Eo '[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}' "$req_err" | head -1)
  test -n "$req_id"
fi
if ! zoa breakglass get "$req_id" --wait-approval >"$wait_out" 2>&1; then
  cat "$wait_out" >&2
  exit 1
fi
grep -Fq 'APPROVAL:  approved' "$wait_out"
grep -Fq 'STATUS:    pending' "$wait_out"
grep -Fq 'PROFILE:   %s' "$wait_out"
get_out=$(zoa breakglass get "$req_id")
grep -Fq 'APPROVAL:  approved' <<<"$get_out"
grep -Fq 'PROFILE:   %s' <<<"$get_out"
echo "%swait=$(jq -nc --arg id "$req_id" --arg profile %q '{request_id:$id,profile:$profile}')"
`, profile, reason, profile, profile, breakglassExecJSONPrefix, profile)
	return breakglassShellScript(body, breakglassExecOKMarker)
}

func breakglassDescribeProfileScript(profile string) string {
	phase := breakglassDescribePhase(profile)
	body := fmt.Sprintf(`
meta=$(zoa breakglass describe %s -o json)
echo "%s%s=$(echo "$meta" | jq -c '{name:.name,scope:.scope,type:.type,description:.description,authorization:.authorization}')"
`, profile, breakglassExecJSONPrefix, phase)
	return breakglassShellScript(body, breakglassExecOKMarker)
}

// breakglassCatalogCombinedScript runs list (json + table + kube scope), human describe,
// and unknown-profile error in one ECS Exec join.
func breakglassCatalogCombinedScript(describeProfile string) string {
	body := fmt.Sprintf(`
json_out=$(zoa breakglass catalog -o json)
echo "$json_out" | jq -e '.items | length > 0' >/dev/null
echo "%scatalog_json=$(echo "$json_out" | jq -c '{items:[.items[]|{name,scope,type}]}')"

tbl=$(zoa breakglass catalog)
echo "$tbl" | grep -Fq NAME
echo "$tbl" | grep -Fq SCOPE
echo "$tbl" | grep -Fq %q

json_kube=$(zoa breakglass catalog --scope kube -o json)
echo "$json_kube" | jq -e '.items | length > 0' >/dev/null
echo "$json_kube" | jq -e 'all(.items[]; .scope=="kube")' >/dev/null

out=$(zoa breakglass describe %s)
echo "$out" | grep -Fq %q
echo "$out" | grep -Fq CAPABILITIES:

if zoa breakglass describe nonexistent_profile >/tmp/bg-describe.out 2>/tmp/bg-describe.err; then
  cat /tmp/bg-describe.err >&2
  exit 1
fi
grep -Fq 'unknown break-glass profile' /tmp/bg-describe.err
`, breakglassExecJSONPrefix, describeProfile, describeProfile, describeProfile)
	return breakglassShellScript(body, breakglassExecOKMarker)
}

func parseBreakglassCatalogProfileNames(scriptOut string) []string {
	raw := extractBreakglassExecJSON(scriptOut, "catalog_json")
	if raw == "" {
		return nil
	}
	var payload struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if json.Unmarshal([]byte(raw), &payload) != nil {
		return nil
	}
	names := make([]string, 0, len(payload.Items))
	for _, item := range payload.Items {
		if item.Name != "" {
			names = append(names, item.Name)
		}
	}
	return names
}

func assertBreakglassExecOK(scriptOut string) {
	Expect(scriptOut).To(ContainSubstring(breakglassExecOKMarker),
		"break-glass exec script did not finish:\n%s", scriptOut)
}

// breakglassPeerGrantPollJoinTimeout returns --exec-script-timeout for the peer-target poll script.
func breakglassPeerGrantPollJoinTimeout(pollAttempts int) string {
	if pollAttempts <= 0 {
		pollAttempts = breakglassPeerGrantPollAttemptsDefault
	}
	if pollAttempts > breakglassPeerGrantPollAttemptsDefault {
		pollAttempts = breakglassPeerGrantPollAttemptsDefault
	}
	secs := pollAttempts*breakglassPeerGrantPollSleepSec + breakglassPeerGrantPollJoinSlackSec
	mins := (secs + 59) / 60
	if mins < 2 {
		mins = 2
	}
	return fmt.Sprintf("%dm", mins)
}

// breakglassSkipReasonFromExec returns a skip reason when the script emitted __ZOA_E2E_BG_SKIP__:<reason>
// (last occurrence — colon required so printf arguments in pasted script source are ignored).
func breakglassSkipReasonFromExec(scriptOut string) (reason string, ok bool) {
	needle := breakglassExecSkipMarker + ":"
	idx := strings.LastIndex(scriptOut, needle)
	if idx < 0 {
		return "", false
	}
	reason = "break-glass exec script skipped"
	rest := scriptOut[idx+len(needle):]
	if cut := strings.IndexAny(rest, "\r\n"); cut >= 0 {
		rest = rest[:cut]
	}
	rest = strings.TrimSpace(rest)
	rest = strings.Trim(rest, "\"")
	if rest != "" {
		reason = rest
	}
	return reason, true
}

// assertBreakglassExecFinished treats __ZOA_E2E_BG_SKIP__ as Ginkgo Skip (virgin env / peer worker lag).
func assertBreakglassExecFinished(scriptOut string) {
	if reason, skipped := breakglassSkipReasonFromExec(scriptOut); skipped {
		ginkgo.Skip(reason)
	}
	assertBreakglassExecOK(scriptOut)
}

// breakglassCredentialScopeForProfile resolves kube vs aws for PS1 stanza assertions.
func breakglassCredentialScopeForProfile(profile string) string {
	if def, ok := breakglass.Get(profile); ok && def.Metadata.Scope != "" {
		return def.Metadata.Scope
	}
	if strings.HasPrefix(profile, "aws_") {
		return breakglass.ScopeAWS
	}
	return breakglass.ScopeKube
}

// breakglassPS1StanzaRegexp matches scope=profile on the [BG: …] line and requires a digit in the
// grant and cred fragments (not a specific TTL shape — only that both clocks rendered).
func breakglassPS1StanzaRegexp(scope, profile string) *regexp.Regexp {
	pat := fmt.Sprintf(`%s=%s[^|]*grant[^|]*[0-9][^|]*cred[^|]*[0-9]`,
		regexp.QuoteMeta(scope), regexp.QuoteMeta(profile))
	return regexp.MustCompile(pat)
}

// assertBreakglassPS1ShowsProfile checks the exec-script reconnect PTY for the public [BG: …] suffix.
func assertBreakglassPS1ShowsProfile(transcript, profile string) {
	scope := breakglassCredentialScopeForProfile(profile)
	Expect(transcript).To(ContainSubstring("[BG:"), transcript)
	re := breakglassPS1StanzaRegexp(scope, profile)
	Expect(transcript).To(MatchRegexp(re.String()),
		"expected break-glass PS1 stanza with grant/cred numeric hints for %q in reconnect transcript", profile)
}

// assertBreakglassPS1AfterActivate runs a minimal second join on the worker session (same pattern as
// cmd_session_exec_test.go) so the login shell re-renders PS1 after activate wrote ~/.config/zoa/breakglass/active.
func assertBreakglassPS1AfterActivate(deployment, targetID string, profiles ...string) {
	Expect(profiles).NotTo(BeEmpty())
	compound := boundarySessionCompoundID(deployment, targetID)
	Expect(compound).NotTo(BeEmpty(), "worker boundary session required for PS1 reconnect")
	reconnect, err := joinBoundaryExecScript(compound, boundaryExecReconnectScript, "2m")
	Expect(err).NotTo(HaveOccurred(), reconnect)
	for _, profile := range profiles {
		assertBreakglassPS1ShowsProfile(reconnect, profile)
	}
}

func breakglassDescribePhase(profile string) string {
	return fmt.Sprintf("describe_%s", profile)
}

func assertBreakglassProfileDescribeJSON(jsonStr, profile string) {
	var meta struct {
		Name          string `json:"name"`
		Scope         string `json:"scope"`
		Type          string `json:"type"`
		Description   string `json:"description"`
		Authorization struct {
			Approval string `json:"approval"`
		} `json:"authorization"`
	}
	Expect(json.Unmarshal([]byte(jsonStr), &meta)).To(Succeed(), jsonStr)
	Expect(meta.Name).To(Equal(profile))
	Expect(meta.Scope).NotTo(BeEmpty())
	Expect(meta.Type).NotTo(BeEmpty())
	Expect(meta.Description).NotTo(BeEmpty())
	Expect(meta.Authorization.Approval).NotTo(BeEmpty())
}

func assertBreakglassProfileDescribeFromExec(scriptOut, profile string) {
	raw := extractBreakglassExecJSON(scriptOut, breakglassDescribePhase(profile))
	Expect(raw).NotTo(BeEmpty(), "missing describe marker for %q in:\n%s", profile, scriptOut)
	assertBreakglassProfileDescribeJSON(raw, profile)
}

func extractBreakglassExecJSON(scriptOut, phase string) string {
	prefix := breakglassExecJSONPrefix + phase + "="
	return extractBoundaryExecScriptJSON(scriptOut, prefix)
}

// recordBreakglassGrantAuditExpectations records both audit rows for a grant UUID. The same id is
// execution_id for breakglass_request (when the grant was first created) and breakglass_activate
// (each activate in this run). On grant_already_active we still know the id from the API hint.
func recordBreakglassGrantAuditExpectations(trail *auditTrail, grantID, targetID string) {
	trail.Record(auditExpectation{Action: "breakglass_request", ExecutionID: grantID, TargetCluster: targetID})
	trail.Record(auditExpectation{Action: "breakglass_activate", ExecutionID: grantID, TargetCluster: targetID})
}

func parseBreakglassRequestIDFromMarker(scriptOut, profile string) string {
	raw := extractBreakglassExecJSON(scriptOut, profile)
	if raw == "" {
		return ""
	}
	var row struct {
		RequestID string `json:"request_id"`
		ID        string `json:"id"`
	}
	if json.Unmarshal([]byte(raw), &row) != nil {
		return ""
	}
	if row.RequestID != "" {
		return row.RequestID
	}
	return row.ID
}

// breakglassListHistoryScript asserts grants from a prior request exist via filtered list + history.
func breakglassListHistoryScript(targetCluster, kubeGrantID, awsGrantID string) string {
	body := fmt.Sprintf(`
target=%q
kube_id=%q
aws_id=%q
list_kube=$(zoa breakglass list -t "$target" --profile kube_read --status active --since 1h -o json)
echo "$list_kube" | jq -e --arg id "$kube_id" '[.items[] | select(.id==$id)] | length > 0'
list_aws=$(zoa breakglass list -t "$target" --profile aws_read --status active --since 1h -o json)
echo "$list_aws" | jq -e --arg id "$aws_id" '[.items[] | select(.id==$id)] | length > 0'
hist_kube=$(zoa breakglass history -t "$target" --profile kube_read --since 1h -o json)
echo "$hist_kube" | jq -e --arg id "$kube_id" '[.items[] | select(.id==$id)] | length > 0'
hist_aws=$(zoa breakglass history -t "$target" --profile aws_read --since 1h -o json)
echo "$hist_aws" | jq -e --arg id "$aws_id" '[.items[] | select(.id==$id)] | length > 0'
`, targetCluster, kubeGrantID, awsGrantID)
	return breakglassShellScript(body, breakglassExecOKMarker)
}

func kubectlAuthCanIMustBe(namespace, verb, resource, want string) string {
	// kubectl auth can-i exits 1 when the answer is "no"; with pipefail that would abort deny probes.
	return fmt.Sprintf(`
ans=$(timeout 90 kubectl auth can-i %s %s -n %s 2>/dev/null | tr -d '\r' | awk 'NF{print $1; exit}') || true
if [ -z "$ans" ]; then ans=no; fi
if [ "$ans" != %q ]; then
  echo "can-i %s %s -n %s: want %q got $ans" >&2
  exit 1
fi
`, verb, resource, namespace, want, verb, resource, namespace, want)
}

// awsEC2PickInstanceIDForDryRun sets shell variable iid for EC2 --dry-run probes (see bg_aws_*_test.go).
// Real ids pass EC2 format checks so IAM is evaluated; invented ids fail as MalformedInstanceID first.
// Do not use --max-items with Reservations[0].Instances[0]: empty slots yield "None" on a second
// line and break --output text (MalformedInstanceID like i-xxx\\nNone).
func awsEC2PickInstanceIDForDryRun() string {
	return `
iid=$(aws ec2 describe-instances \
  --filters Name=instance-state-name,Values=running,stopped,pending,stopping \
  --query 'Reservations[].Instances[].InstanceId' \
  --output text 2>/dev/null | tr '\t' '\n' | grep -E '^i-[0-9a-f]{8,17}$' | head -1)
if [ -z "$iid" ]; then
  echo "no EC2 instance for dry-run probes (describe-instances empty)" >&2
  exit 1
fi
`
}

// awsDryRunEC2APIProbe runs aws ec2 <api> --instance-ids "$iid" --dry-run; wantAllowed selects
// DryRunOperation vs UnauthorizedOperation/AccessDenied (see file comments on bg_aws_read_test.go).
func awsDryRunEC2APIProbe(api string, wantAllowed bool) string {
	if wantAllowed {
		return fmt.Sprintf(`
out=$(aws ec2 %s --instance-ids "$iid" --dry-run 2>&1) || true
echo "$out" | grep -Eiq 'DryRunOperation|dry-run' || {
  echo "expected DryRunOperation for ec2 %s --dry-run" >&2
  echo "$out" >&2
  exit 1
}
`, api, api)
	}
	return fmt.Sprintf(`
out=$(aws ec2 %s --instance-ids "$iid" --dry-run 2>&1) || true
echo "$out" | grep -Eiq 'UnauthorizedOperation|AccessDenied|not authorized' || {
  echo "expected UnauthorizedOperation/AccessDenied for ec2 %s --dry-run" >&2
  echo "$out" >&2
  exit 1
}
`, api, api)
}

func awsSTSSmoke() string {
	return `
aws sts get-caller-identity --output json | jq -e '.Arn and .Account'
arn=$(aws sts get-caller-identity --query Arn --output text)
echo "$arn" | grep -Fq 'zoa-bg-aws-'
role=${arn#*assumed-role/}
role=${role%%/*}
test -n "$role"
`
}

// AWS break-glass helpers: shared STS smoke and EC2 dry-run primitive. Profile-specific probe
// bodies live in bg_aws_*_test.go. IAM shape is owned by rosa-seaplane terraform, not these tests.

func breakglassParallelKubeAWSPromptScript(reason string) string {
	body := breakglassRequestActivate("kube_read", reason) +
		breakglassRequestActivate("aws_read", reason) +
		breakglassParallelKubeAWSCredsProbes()
	return breakglassShellScript(body, breakglassExecOKMarker)
}

func breakglassParallelKubeAWSCredsProbes() string {
	return `
test -n "${KUBECONFIG:-}"
test -n "${AWS_SHARED_CREDENTIALS_FILE:-}"
test -z "${AWS_PROFILE:-}"
` + kubectlAuthCanIMustBe("argocd", "get", "pods", "yes") + awsSTSSmoke()
}

func breakglassPeerTargetType(targetType string) string {
	switch strings.ToLower(targetType) {
	case "rc":
		return "mc"
	case "mc":
		return "rc"
	default:
		return ""
	}
}

// breakglassPeerTargetActivateDeniedScript runs in the original boundary session. Break-glass list/history
// is in-VPC only (ZOA_API_URL in task); laptop Access plane must not call breakglass. Polls peer target
// history from the task until the parallel RC/MC worker creates an active grant, then activate must fail.
func breakglassPeerTargetActivateDeniedScript(peerTargetCluster string, pollAttempts int) string {
	if pollAttempts <= 0 {
		pollAttempts = breakglassPeerGrantPollAttemptsDefault
	}
	if pollAttempts > breakglassPeerGrantPollAttemptsDefault {
		pollAttempts = breakglassPeerGrantPollAttemptsDefault
	}
	body := fmt.Sprintf(`
peer_target=%q
peer_id=""
attempts=%d
sleep_secs=%d
poll_i=0
while [ "$poll_i" -lt "$attempts" ]; do
  poll_i=$((poll_i + 1))
  printf '%%s:%%s/%%s\n' %q "$poll_i" "$attempts"
  peer_id=""
  if hist_json=$(zoa breakglass history -t "$peer_target" --status active --since 2h -o json 2>/dev/null); then
    peer_id=$(printf '%%s' "$hist_json" | jq -r '[(.items // [])[] | select(.id != "") | .id][0] // empty' 2>/dev/null) || peer_id=""
  fi
  if [ -n "$peer_id" ]; then
    break
  fi
  sleep "$sleep_secs"
done
if [ -z "$peer_id" ]; then
  printf '%%s:no active grant on peer target %%s after %%dx%%ds (parallel RC/MC session-flow may not have created peer grants yet)\n' \
    %q "$peer_target" "$attempts" "$sleep_secs"
  exit 0
fi
if zoa breakglass activate "$peer_id" 2>&1 | tee /tmp/bg-xfail; then
  echo "expected activate of peer target grant to fail" >&2
  exit 1
fi
grep -Eiq 'target_mismatch|HTTP 403' /tmp/bg-xfail || {
  cat /tmp/bg-xfail >&2
  exit 1
}
`, peerTargetCluster, pollAttempts, breakglassPeerGrantPollSleepSec, breakglassExecPollMarker, breakglassExecSkipMarker)
	return breakglassShellScript(body, breakglassExecOKMarker)
}

// breakglassGrantAlreadyActiveReactivateScript runs on a dedicated boundary task (fresh fail-closed shell)
// while the grant remains active for this target from the shared session flow above.
func breakglassGrantAlreadyActiveReactivateScript(profile, reason string) string {
	// No breakglassFailClosedBody: grant stays active on the target while this dedicated task starts.
	body := fmt.Sprintf(`
if zoa breakglass request %s --reason %q 2>/tmp/bg-dup.err; then
  echo "expected duplicate %s request to fail with grant_already_active" >&2
  exit 1
fi
grep -Eiq 'grant_already_active|activate with: zoa breakglass activate|HTTP 409' /tmp/bg-dup.err
grant_id=$(grep -Eo '[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}' /tmp/bg-dup.err | head -1)
if [ -z "$grant_id" ]; then
  cat /tmp/bg-dup.err >&2
  exit 1
fi
if ! zoa breakglass activate "$grant_id" -o json >/dev/null; then
  echo "activate after duplicate hint failed (see ZOA API / Lambda logs for provision errors)" >&2
  exit 1
fi
test -n "${KUBECONFIG:-}"
`, profile, reason, profile)
	if strings.HasPrefix(profile, "kube_") {
		body += kubectlAuthCanIMustBe("argocd", "get", "pods", "yes")
	}
	if strings.HasPrefix(profile, "aws_") {
		body += awsSTSSmoke()
	}
	return breakglassShellScript(body, breakglassExecOKMarker)
}

func peerTargetIDForType(deployment, peerType string) (string, error) {
	out, err := runZoaAccess("targets", deployment, "-o", "json")
	if err != nil {
		return "", err
	}
	rows, err := parseSessionTargetsJSON(out)
	if err != nil {
		return "", err
	}
	return sessionTargetIDForType(rows, peerType)
}

func TestBreakglassSkipReasonFromExec_WhenPastedScriptAndRuntimeOutput_ItShouldPreferRuntimeLine(t *testing.T) {
	transcript := "paste line with \"__ZOA_E2E_BG_SKIP__\" as printf arg\n" +
		"__ZOA_E2E_BG_POLL__:40/40\n" +
		"__ZOA_E2E_BG_SKIP__:no active grant on peer target eph-rc after 40x15s (parallel RC/MC session-flow may not have created peer grants yet)\n"

	reason, ok := breakglassSkipReasonFromExec(transcript)
	if !ok {
		t.Fatal("expected skip")
	}
	if reason == "" || reason == "break-glass exec script skipped" {
		t.Fatalf("unexpected reason: %q", reason)
	}
	if reason == "no active grant on peer target ${peer_target} after ${attempts}x${sleep_secs}s" {
		t.Fatalf("parsed pasted script, not runtime output: %q", reason)
	}
}

func TestBreakglassSkipReasonFromExec_WhenNoColonSuffix_ItShouldNotSkip(t *testing.T) {
	_, ok := breakglassSkipReasonFromExec("only \"__ZOA_E2E_BG_SKIP__\" in source\n")
	if ok {
		t.Fatal("expected no skip without marker colon output line")
	}
}

func TestBreakglassPeerGrantPollJoinTimeout_WhenDefaultAttempts_ItShouldCoverSleepBudget(t *testing.T) {
	got := breakglassPeerGrantPollJoinTimeout(breakglassPeerGrantPollAttemptsDefault)
	if got != "12m" {
		t.Fatalf("join timeout = %q, want 12m (40*15s + slack)", got)
	}
}
