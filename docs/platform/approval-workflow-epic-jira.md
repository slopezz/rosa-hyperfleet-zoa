# ROSAENG-60292 — Epic (Jira working copy)

Engineering draft for pasting into Jira (wiki markup in fenced blocks). Canonical product narrative: [approval-workflow-proposal.md](approval-workflow-proposal.md).

---

## Summary

**ZOA approval workflow — peer approval for Trusted Actions and break-glass**

---

## Description (wiki)

```
h4. Context — what is ZOA approval workflow?

ZOA grew organically: Trusted Actions first at the CLI root; boundary sessions and break-glass later as explicit families (zoa session …, zoa breakglass …). Before peer approval ships, align TA under zoa action … with the same list/history patterns as the other pillars. Approve and reject live under zoa action … and zoa breakglass … — not a root zoa approve with a type flag — so the CLI tells Access/API whether the id is a TA execution or a break-glass request and which DynamoDB store to use, with uniform UX across pillars.

Today all catalog entries use authorization.approval none. Break-glass has status vs approval and explicit activate after approval; TA dispatches immediately. Shared approve HTTP by UUID alone is provisional. This epic adds shared approval logic, pillar-local approve/reject, TA gating with explicit dispatch after approval, break-glass when peers are required, interim approver roster in a central bucket (LDAP subset for ROSA/Seaplane; IAM Identity Center later), plus e2e and observability. Target authZ background: [gist|https://gist.github.com/jmelis/cf4d564ff34909f208557315fd71eed0].

*No approval notifications in v1* — no Slack, email, or pager when something waits on peers. The requester asks a colleague out-of-band. When create returns approval_required, the API includes a *copy-paste hint* (ready-made CLI one-liner) so an approver can run approve from a laptop via Access (primary) or from boundary via API.

*Platform environment* flows Seaplane → central deployment/target registry (SSM) → session at session_start → boundary/API policy context. Catalog approval rules may allow *self-approval* in lower/non-prod tiers (e.g. ephemeral CI) while forbidding it in production — enables full approval e2e with one principal in dev without weakening prod.

----

h4. TL;DR

Deliver central roster infra first, then pillar CLI alignment, seaplane Lambda wiring, and approval core in parallel where dependencies allow. Document steady-state behavior across repos when those implementation stories complete. E2e and observability with core. Pillar approve/reject on laptop uses deployment-prefixed ids.

----

h4. What will be delivered

* rosa-hyperfleet-zoa: pillar CLI; pkg/approval; pillar approve/reject; TA approval column; remove Worker dispatchApproved on approve; explicit TA dispatch step; break-glass peer create gating
* rosa-seaplane: zoa-access/zoa-lambda env (directory, director UIDs, ZOA_PLATFORM_ENVIRONMENT); cross-account S3 read; deployment registry environment field
* rosa-seaplane-internal: central roster bucket, Git-published JSON subset, RC SSM coordinates
* Docs, e2e, Prometheus/EMF per child stories

----

h4. Acceptance Criteria

||#||Criterion||
|1|SRE uses zoa action and zoa breakglass for list, history, approve, and reject; legacy root TA verbs retired once environments standardize on pillars|
|2|Peer-required TA: approval pending until peers approve; SRE explicitly launches approved work (break-glass activate analogue); no auto-dispatch on approve or worker fan-out from approval alone|
|3|Peer-required break-glass: request, breakglass approve, activate; no auto-active on create when peers required|
|4|Laptop Access: action approve deployment/execution-id and breakglass approve deployment/request-id; boundary: family-scoped id under correct API scope|
|5|Policy fails closed on bad roster; self-approval allowed only when effective catalog + session/platform environment permit it; audit captures decisions|
|6|No notification channel for pending approvals in epic scope|
|7|approval_required responses include approver copy-paste hint (laptop Access path documented as default)|
|8|Interim central roster; Lambdas read cross-account; IdC documented as follow-on, not v1 blocker|
|9|Deployment/target registry and session carry platform environment; e2e and observability stories met; operator docs match shipped behavior|
```

---

## Child stories (7)

| #   | Summary                                                                                |
| --- | -------------------------------------------------------------------------------------- |
| 1   | ZOA CLI pillar alignment — action, session, break-glass families                       |
| 2   | ZOA Approval workflow Core — shared approval, pillar approve/reject, TA dispatch       |
| 3   | ZOA Approval workflow Infrastructure — seaplane Lambda wiring and platform environment |
| 4   | ZOA Approval directory Infrastructure — central bucket and interim roster              |
| 5   | ZOA Approval workflow Documentation — operator, platform, and API reference            |
| 6   | ZOA Approval workflow E2E — peer lifecycle                                             |
| 7   | ZOA Approval workflow Observability — metrics, alerts, monitoring e2e                  |

Full story text: sections below in this file.

---

## Orden de dependencias

1. Story **4** (bucket/roster/SSM)
2. En paralelo: **1**, **3**, **2** (tras handoff; **1** puede ir antes)
3. Story **5** se cierra junto con **1 + 2 + 3**
4. Stories **6** y **7** con **2**

**ROSAENG-60593:** diseño/gist — cerrar aparte; no sustituye Story 5.

---

## Story 1 — CLI pillar alignment

**Summary:** `ZOA CLI pillar alignment — action, session, break-glass families`

```
h4. Overview

rosa-hyperfleet-zoa CLI: move Trusted Actions from root verbs into zoa action …; keep zoa session … and zoa breakglass … as peer families. Align list / history (mine vs fleet, OPERATOR column rules) across pillars. Uniform AWS-style UX is a product requirement and prerequisite for zoa action approve|reject vs zoa breakglass approve|reject — Access/API infer TA vs break-glass and Dynamo store from the family path, not a --type flag or UUID table probe.

h4. Scope

* `internal/cli`: pillar parents `action.go`, `session.go`, `breakglass.go`; per-verb files (`action_run.go`, `action_list.go`, `action_history.go`, `action_get.go`, …; `session_list.go`, `session_get.go`, …; existing breakglass commands)
* Shared helpers: `listscope.go` (`helpListVsHistory`, `listTableShowOperator`); `register*ListFlags` / `*ListOpts` pattern on all three pillars
* API client + Access: `mine=true` on list; session get on Access; `pkg/api/list_query.go` for mine vs fleet on API and Access handlers
* Root command groups in `root.go` (Discovery, Boundary, Break-glass, Trusted Actions, Audit)
* Target subcommands documented: zoa action catalog|describe|run|list|history|get|output|logs|download; zoa session start|join|list|history|get|terminate; zoa breakglass catalog|describe|request|list|history|get|activate
* Operator docs: `docs/reference/cli-reference.md`, operator-workflow cross-links; functional e2e specs named by pillar (`cmd_action_*`, `cmd_session_*`, …)
* Optional short rollout: legacy root TA commands and CLI/API compat for skewed Lambda versions — removed once environments catch up; not documented as steady-state

h4. Acceptance Criteria

||#||Criterion||
|1|cli-reference canonical trees for zoa action, zoa session, zoa breakglass|
|2|list = mine=true; history = fleet audit; --operator only on history — identical contract on session, action, breakglass|
|3|Unit tests (`history_test.go`, pillar list tests) and smoke e2e invoke pillar commands|
|4|Platform approval-workflow doc states per-family approve/reject routing rationale|
|5|Handlers enforce mine=true rejects operator filter; session list/history and execution list/history audit rules unchanged in intent|
```

---

## Story 2 — Approval workflow Core

**Summary:** `ZOA Approval workflow Core — pkg/approval, pillar approve/reject, TA dispatch`

```
h4. Overview

rosa-hyperfleet-zoa application layer: shared peer approval for TA and break-glass on HANDLER_MODE=api and Access Lambda. Pillar-explicit HTTP and CLI. Laptop compound ids via Access; boundary ids scoped by ZOA_API_URL deployment.

TA: approval is a decision only — same mental model as break-glass approve then activate. Remove automatic TA dispatch when approval becomes approved (including Worker reconciler paths that self-invoke execute solely from an approval transition). SRE explicitly launches an approved execution in a second step.

*Notifications:* out of scope for this epic — no push/email/Slack to approvers. Requester coordinates peers manually.

*Copy-paste hint:* when TA run or break-glass create returns approval_required (HTTP 202 or agreed envelope), response body includes a stable `approval_hint` (or equivalent) with a full command line for an approver — typically `zoa action approve <deployment>/<execution-id>` or `zoa breakglass approve <deployment>/<request-id>` on laptop (Access); boundary variant uses pillar command + scoped id under API.

h4. Scope

* `pkg/approval/` (or agreed name): directory provider, policy evaluation (fail closed), shared Approve/Reject core, audit helpers (`decided_by`, `decided_at`, directory metadata)
* Refactor from `pkg/api/breakglass_workflow.go` / `breakglass_approval.go`; thin HTTP adapters per pillar
* Executions table / store: add `approval` column and peer fields; create may return `approval_required` when effective policy needs peers; lifecycle must not dispatch on create
* Remove Worker auto-dispatch on approve: delete or disable reconciler `dispatchApproved` / approval-driven `route=execute` fan-out; keep async poll, timeout, GC, reaper, break-glass expire
* TA second step: explicit dispatch API + CLI (e.g. zoa action run with execution id only, loading frozen params from row) — document in cli-reference; API hints on create/approve responses
* Break-glass: gate `ApproveBreakglassOnCreateWhenNoPeerWorkflow` when catalog requires peers; `activate` unchanged after approve
* CLI: `zoa action approve|reject`, `zoa breakglass approve|reject`; compound `deployment/id` on laptop; deprecate root `zoa approve|reject` for new flows when pillar commands ship
* HTTP: pillar-keyed approve/reject routes (replace long-term reliance on `/api/v0/approve/{id}` table probe)
* *Access Lambda (HANDLER_MODE=access):* today sessions, targets, deployments discovery; extend registered routes so Access serves laptop approve/reject for *both* pillars (break-glass + TA executions), same per-mode route allowlist pattern as existing Access handlers — may require execution store on Access or cross-invoke regional API for MC-scoped ids; majority of approvers use laptop/Access not boundary
* API Lambda keeps boundary-scoped pillar approve/reject; identity bridge unchanged
* List/history: `--approval`, `--decided-by` (and peers) on action list/history aligned with break-glass list filters where applicable
* Policy context: merge catalog `authorization.approval` with *session.platform_environment* (set at session_start from deployment/target registry — seaplane story) and deployment-tier fallback `ZOA_PLATFORM_ENVIRONMENT` on Lambda; support rules such as allow self-approval when environment in lower/non-prod set, deny in production
* Session store + `POST /sessions/start`: persist environment on session row; propagate to boundary task env or API evaluation context for work done in that session
* Audit: distinct events for TA vs break-glass approve/reject; no silent dispatch on approve

h4. Acceptance Criteria

||#||Criterion||
|1|Approve/reject hits correct Dynamo store via pillar route — no break-glass-first UUID probe as contract|
|2|Peer-required TA: row approval=pending after create; approve does not run TA; explicit second step dispatches with frozen params|
|3|Worker does not execute peer-approved TA rows without explicit requester dispatch|
|4|Peer-required break-glass: no auto-active on create; approve → activate path works|
|5|approval_required create/run responses include copy-paste approver hint; docs state no automated notifier in v1|
|6|Self-approval denied when policy + environment forbid it; allowed in configured lower tiers; stable errors otherwise|
|7|Access route table documents approve/reject for both pillars; laptop compound id routing works for TA and break-glass|
|8|Catalog approval none: TA and break-glass behavior matches today (including auto-approve on break-glass create when none)|
|9|Unit/integration tests for policy, store transitions, dispatch gating, hint field, and environment-aware self-approval|
```

---

## Story 3 — Approval workflow Infrastructure (seaplane)

**Summary:** `ZOA Approval workflow Infrastructure — seaplane Lambda env and cross-account roster`

```
h4. Overview

rosa-seaplane regional platform: thread approval-directory coordinates from internal SSM into zoa-access and zoa-lambda; IAM for central S3 roster read; *platform environment* from GitOps into Lambdas and into *central-account* deployment/target metadata consumed on every `zoa session start`.

h4. Scope

* Read RC SSM parameter (coordinates from internal story): bucket, key, central account id, schema version — into rendered `config/` and pipeline Terraform inputs (`terraform.json` / zoa module vars)
* Terraform modules `zoa-access`, `zoa-lambda` (and MC variants): Lambda environment variables, e.g. `ZOA_APPROVAL_DIRECTORY_BUCKET`, `ZOA_APPROVAL_DIRECTORY_KEY`, `ZOA_APPROVAL_DIRECTORY_CENTRAL_ACCOUNT_ID`, `ZOA_APPROVAL_DIRECTOR_UIDS`, `ZOA_PLATFORM_ENVIRONMENT`
* IAM policies on Access and API execution roles (RC + MC): `s3:GetObject` (+ KMS decrypt if used) on central roster bucket
* `config/<env>/defaults.yaml`: `platform_environment` tier (`eph-dev`, `eph-ci`, `int`, `stage`, `prot`); director UID list per environment; render into regional and MC ZOA stacks
* *Central registry (central account SSM):* extend deployment and target records written by platform Terraform with an `environment` field (same tier vocabulary); Access/session_start read this so each session inherits the environment of the chosen deployment/target — feeds ZOA approval policy (self-approval in lower envs, not prod)
* CLI discovery: `zoa deployments` / `zoa targets` show ENVIRONMENT column from registry
* Optional boundary injection: thread tier into boundary task definition env from Access at session_start when Core needs it in-container
* CI/Tekton e2e inputs pass platform tier where harness needs it
* No roster JSON content committed in seaplane — only coordinates, IAM, and environment labels

h4. Acceptance Criteria

||#||Criterion||
|1|Terraform plan/apply for a region shows Lambda env vars populated when SSM handoff exists|
|2|MC API Lambda role included in cross-account roster read alongside RC Access/API|
|3|Central-account deployment and target SSM/registry entries include `environment`; RC regional `ZOA_PLATFORM_ENVIRONMENT` matches config tier|
|4|Session start in ZOA can resolve environment from selected deployment/target metadata (contract documented between seaplane publish shape and Access handler)|
|5|No peer-approval catalog change required for this story to merge — behavior neutral until Core enables peers|
```

---

## Story 4 — Approval directory Infrastructure (internal)

**Summary:** `ZOA Approval directory Infrastructure — central bucket and interim LDAP subset roster`

```
h4. Overview

rosa-seaplane-internal: private central-account S3 bucket and Git-reviewed employee roster subset (ROSA / Seaplane operators) for interim approver policy. IAM Identity Center is the long-term target; this epic proves the approval flow without IdC dependency.

h4. Scope

* Terragrunt/Terraform in internal: `aws_s3_bucket` (encryption, block public access, tagging), bucket policy allowing GetObject from known RC/MC account IDs (from account snapshot / env config)
* Roster object: JSON array or map with minimum fields `uid`, `manager`; optional `country` deferred; no email in v1 object
* Git-tracked source under internal data path per environment → `aws_s3_object` on apply (or agreed publish process)
* RC SSM String parameter (e.g. `/infra/zoa/approval-directory`) JSON: `bucket`, `key`, `central_account_id`, `schema_version`
* Coordinate with seaplane Story 3 if central-account deployment/target registry objects live in the same Terraform workspace — roster bucket vs registry are separate concerns but same account
* Runbook: how operators refresh roster when team membership changes; security review for data minimization
* Document IdC as follow-on epic — swapping backend must not change ZOA operator CLI

h4. Acceptance Criteria

||#||Criterion||
|1|Apply in target env creates bucket, object, and SSM; seaplane consumers can read parameter from RC|
|2|Bucket policy least-privilege: only seaplane RC/MC roles from configured accounts|
|3|Sample roster for eph-dev (or stage) validates director-chain policy in Core integration tests|
|4|IdC explicitly out of scope for epic completion|
```

---

## Story 5 — Documentation

**Summary:** `ZOA Approval workflow Documentation — operator, platform, and API reference`

```
h4. Overview

Steady-state documentation across repositories when pillar, Core, and infra stories complete. Operator-facing text only — no internal design proposal markdown in repo, no rollout narrative in cli-reference.

h4. Scope

* rosa-hyperfleet-zoa: `docs/platform/approval-workflow.md`, `docs/reference/cli-reference.md` (pillar approve/reject, TA two-step dispatch, *no notifications — manual peer ask*, *copy-paste hint* on approval_required), `docs/reference/api-reference.md` (pillar routes, compound ids, hint field), `docs/platform/worker-routes.md` (no auto-dispatch on approve), `docs/platform/lambda-model.md` (Access approve/reject surfaces), trusted-actions and break-glass execution guides
* Document environment-driven self-approval (lower vs prod) and session environment propagation
* rosa-seaplane: platform/env doc for `platform_environment` and Lambda approval env vars as needed
* rosa-seaplane-internal: roster publish and SSM handoff for platform engineers
* Link [gist|https://gist.github.com/jmelis/cf4d564ff34909f208557315fd71eed0] for authZ background where appropriate

h4. Acceptance Criteria

||#||Criterion||
|1|Operator can follow docs for peer TA flow: run → action approve → explicit dispatch; break-glass: request → breakglass approve → activate|
|2|API reference documents pillar approve/reject and laptop deployment/id forms|
|3|No steady-state doc for root zoa approve with type flag or UUID probe contract|
|4|Close story together with completion of Stories 1, 2, 3, and 4 implementation|
```

---

## Story 6 — E2E

**Summary:** `ZOA Approval workflow E2E — peer lifecycle`

```
h4. Overview

rosa-hyperfleet-zoa functional suite: peer-required TA and break-glass paths, *laptop (Access) and boundary (API)* approve paths, environment-aware self-approval in ephemeral — depth comparable to break-glass e2e (75954).

h4. Scope

* Ginkgo specs: zoa action run (or create) → zoa action approve → explicit dispatch; zoa breakglass request → zoa breakglass approve → zoa breakglass activate
* *Dual surface:* at least one spec approves from laptop via Access (compound deployment/id); at least one from boundary via API pillar commands
* Ephemeral / lower tier: policy allows *self-approval* — same CI principal requests and approves to prove flow end-to-end without second human
* Stage-or-prod-shaped negative (or policy unit): self-approve rejected when environment is production-class
* Two principals (requester ≠ approver) for peer-required tests where self-approval is off
* Assert create response includes copy-paste `approval_hint` when approval_required
* Negatives: invalid id, dispatch before approve
* Regression: `authorization.approval: none` smoke paths unchanged
* Label smoke vs full per existing e2e conventions (`docs/e2e-testing.md`)

h4. Acceptance Criteria

||#||Criterion||
|1|Ephemeral CI runs TA and break-glass happy path with explicit second-step dispatch|
|2|Approve alone does not dispatch TA; break-glass still needs activate after approve|
|3|Access-path and API-path approve both covered in suite (or documented skip with ticket)|
|4|Self-approval succeeds in ephemeral when catalog+environment allow; fails when prod rules simulated|
|5|Describe titles reference zoa action / zoa breakglass and Access vs boundary where relevant|
```

---

## Story 7 — Observability

**Summary:** `ZOA Approval workflow Observability — metrics, alerts, monitoring e2e`

```
h4. Overview

Regional observability for approval decisions, policy denials, and directory load failures — bar aligned with break-glass EMF/Prometheus work (75955).

h4. Scope

* EMF or Prometheus metrics on Access and API Lambdas: approval outcomes by pillar/kind, policy_denied, directory_load_error (names TBD in implementation)
* `argocd/config/regional-cluster/alerting-rules` PrometheusRule CRs for approval/directory SLOs; recording rules if needed
* Grafana dashboard updates in observability stack as required
* `test/e2e-monitoring` and/or `ci/promtool-test` for new rules
* `docs/platform/observability.md` (or equivalent) catalog new signals

h4. Acceptance Criteria

||#||Criterion||
|1|IC can correlate approval failures and directory errors in Thanos/Grafana|
|2|Alert fires on sustained directory unreadable or approval error rate (threshold agreed with IC)|
|3|Monitoring smoke validates rules load; promtool tests pass for new recording/alerting rules|
```

---

## Orden sugerido (dependencias)

| Orden | Stories                          |
| ----- | -------------------------------- |
| 1     | 4 — bucket/roster/SSM            |
| 2     | 1, 3, 2 en paralelo tras handoff |
| 3     | 5 con cierre de 1+2+3+4          |
| 4     | 6, 7 con Core                    |

**60593:** gist/diseño — fuera de este set.
