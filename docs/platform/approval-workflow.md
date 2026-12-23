# ZOA approval workflow (Trusted Actions + break-glass)

Design and behavior for **peer approval** on TAs and break-glass. Target architecture: [ZOA Trusted Actions Authorization (gist)](https://gist.github.com/jmelis/cf4d564ff34909f208557315fd71eed0) (OPA/Rego, approval records, Rover snapshots).

**Implementation proposal (epic):** [approval-workflow-proposal.md](approval-workflow-proposal.md) — **interim** static central S3 employee directory (until IAM Identity Center; swappable directory provider), shared `pkg/approval`, CLI routing, TA execute-after-approve. This page remains the **operational baseline** for what is in the tree today.

## Operational status

| Layer                                          | Today                                                                                                                                                                                                                                          |
| ---------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Operator experience**                        | Every shipped TA and break-glass profile uses `authorization.approval: "none"`. Nothing waits on a peer — TAs dispatch after reason validation; break-glass **create** auto-approves and sets lifecycle **`active`** in the same HTTP request. |
| **Already in code (not turned on in catalog)** | Shared `approval` metadata; break-glass **`status` vs `approval`** on Dynamo rows; peer **`POST /api/v0/approve                                                                                                                                | reject/{id}`** on **Access** and **API**; laptop **`zoa approve`/`zoa reject`**; `NeedsApproval`, `ApproveBreakglassRequest`, create-time auto path in `breakglass_workflow.go`. TA execution approve/reject returns **501** until the epic wires dispatch gating. |
| **Short-term epic**                            | Peer-required profiles/actions, OPA/Rego evaluation, approval records, split HTTP routes, boundary **`zoa breakglass approve                                                                                                                   | reject`**, TA **`--wait` on approval**, optional **`ZOA_ENVIRONMENT`** merges. **APIs, CLI, and row shapes may still change** before this is production-default — treat the sections below as the working design, not a frozen contract.                           |

## Decisions (implemented baseline)

1. **Single vocabulary for “no workflow”:** `authorization.approval: "none"` — same field name in `pkg/actions` (TAs) and `pkg/breakglass` (break-glass profiles).
2. **Shipped catalog:** Every shipped TA and every break-glass profile is **`none`** today. A **reason** (Jira / PagerDuty) is still required via `pkg/reason` / CLI `ZOA_REASON`.
3. **No deployment-wide approval bypass env var.** When profile metadata is `none`, create handler calls `ApproveBreakglassOnCreateWhenNoPeerWorkflow` (same `ApproveBreakglassRequest` as laptop approve), not a Lambda toggle.
4. **Break-glass still creates `status=pending` first**, then transitions lifecycle to **`active`** in the same HTTP request when the **profile catalog** has `authorization.approval: "none"` via `ApproveBreakglassOnCreateWhenNoPeerWorkflow`. Audit may record synthetic approver `auto`; the **Dynamo row** leaves `decided_by` / `decided_at` empty (`approval` = `approved`, lifecycle `status` = `active`).
5. **Peer approve/reject (HTTP in code):** shared `/approve/{id}` and `/reject/{id}` on Access and API — see [UUID disambiguation](#approve--reject-same-uuid-how-does-the-system-know) (provisional table probe today; not a long-term contract).
6. **`ZOA_ENVIRONMENT`** (platform tier from Terraform/GitOps) is **deferred** until the workflow epic; operators do not set it.
7. **Future strictness** is expressed as an **approval object** (`min_count`, `approver`, `ttl`, …) per the gist — not as named tiers on metadata.

## Approve / reject: same UUID, how does the system know?

Break-glass **request IDs** and TA **execution IDs** are both random UUIDs. They are **not** guaranteed unique across DynamoDB tables; collision is negligible in practice but the shared `/approve/{id}` route must still disambiguate pillars.

**No firm decision yet** on the long-term shape. What ships today is a **first step** only so laptop `zoa approve` / `zoa reject` can exercise break-glass peer paths before the workflow epic. Expect this to change.

### Implemented today (provisional)

On `POST /api/v0/approve/{id}` and `POST /api/v0/reject/{id}` (Access and API), after parsing `{id}` (Access also accepts compound **`{deployment}/{id}`** for routing — same idea as sessions, **not** part of grant identity):

1. **`Get(id)` on the break-glass table** → break-glass approve/reject (`pkg/api/breakglass_approval.go`).
2. Else **`Get(id)` on the executions table** → TA path (**501** until TA peer workflow lands).
3. Else **404**.

There is no `kind` query param, path prefix, or required body field yet — only **table probe order** (break-glass before executions). Audit keys stay pillar-specific (`requestId` vs `executionId`).

### Likely directions (workflow epic — not committed)

Any of these (or a combination) may replace blind probing:

| Direction                              | Idea                                                                                                                                                            |
| -------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Split routes**                       | Pillar-specific URLs (below) so the handler never guesses — preferred end state.                                                                                |
| **Explicit kind**                      | Query param or JSON field on approve/reject (`breakglass` vs `execution`) when shared opaque routes remain as wrappers.                                         |
| **Compound id**                        | Laptop path like sessions: `zoa approve <deployment>/breakglass/<uuid>` or `…/execution/<uuid>` so Access routing and pillar are explicit (exact spelling TBD). |
| **Separate tables + approval records** | Shared approval store keyed independently of execution/request rows (gist).                                                                                     |

Until one of the above lands, treat the current **break-glass-first** probe order as **implementation detail**, not an API guarantee for integrators.

## Approve / reject: API surfaces and CLI (current + planned)

### HTTP (planned split — workflow epic)

Explicit pillars instead of table probing:

| Pillar         | Planned approve                                 | Planned reject  | Lambda                       |
| -------------- | ----------------------------------------------- | --------------- | ---------------------------- |
| Break-glass    | `POST /api/v0/breakglass/requests/{id}/approve` | `POST …/reject` | Access (laptop) and/or API   |
| Trusted Action | `POST /api/v0/executions/{id}/approve`          | `POST …/reject` | TBD (likely Access + policy) |

Today’s shared `/approve/{id}` on Access may stay as a thin wrapper (deployment in path) or deprecate after migration.

### CLI

| Where           | Talks to                                            | ID / routing                                                                                                                                                               |
| --------------- | --------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Laptop**      | **Access** Lambda (SigV4, config / SSM deployment)  | `zoa approve <deployment>/<request-id>` — **deployment** picks which regional Access URL to call; required because one laptop sees many deployments.                       |
| **Boundary**    | **API** Lambda (`ZOA_API_URL`; deployment implicit) | Break-glass: `request` / `get` / `activate` use **request UUID only** — no `deployment/` prefix. Peer approve/reject: **HTTP on API today**; CLI **`zoa breakglass approve | reject <id>`** planned (prefer over laptop `zoa approve` with a redundant deployment). |
| **TA (future)** | API for dispatch; Access or API for approve         | `zoa run … --wait` vs `zoa executions approve <id>` (or similar) — pillar-specific, not shared opaque `zoa approve` in the boundary.                                       |

**Rationale:** `deployment/` is an **Access routing key**, not part of the grant identity. Inside ECS boundary, `ZOA_API_URL` already scopes the target VPC; forcing `deployment/request-id` on approve would duplicate session metadata and invite mistakes.

## Behavior in production today

### Trusted Actions

- Metadata: `approval: "none"` on all actions.
- Dispatch: does not gate on approval; executions go to `dispatched` after reason + validation.

### Break-glass

- Metadata: **`approval: "none"` on all shipped profiles today** (workflow epic will add peer-required profiles). Shorter `DefaultGrantHours` on elevated profiles is **grant duration**, not approval policy.
- Create: `POST /breakglass/requests` → row starts `status=pending`, `approval=pending`; if catalog `approval: none`, **`ApproveBreakglassOnCreateWhenNoPeerWorkflow`** transitions lifecycle to **`active`** in the same request (synthetic approver `auto` in audit only). When profiles require peer workflow, that call is a no-op and both columns stay `pending`.
- Logic lives in `pkg/api/breakglass_workflow.go` — driven only by **profile catalog metadata**, like TA dispatch ignoring approval when `none`.
- **Three-step UX (always):** request (boundary) → approve (peer / auto when `none`) → **`zoa breakglass activate <id>`** (operator, boundary). CLI **`--wait`** on `request` / `get` polls with a **stderr progress line** (like `zoa run --wait`) until lifecycle **`active`**, **`denied`**, or **`expired`**, then prints **`✓`/`✗` + elapsed** on stderr and **metadata on stdout** (or JSON envelope with `next_step`); it **never** calls activate.
- **Task binding:** only the **same boundary ECS task** that created the request may call `POST …/requests/{id}/activate`. Stored `creatorTaskId` is the full **32-character ECS task id** from the boundary task role session name.

### Operators

| Surface        | Flow                                                                                                                                  |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------- |
| TA             | `zoa run … --reason TICKET`                                                                                                           |
| Break-glass    | `zoa breakglass request <profile> --reason TICKET` → peer `zoa approve …` when needed → **`zoa breakglass activate <id>`** (explicit) |
| Track approval | `zoa breakglass get <id> --wait` (decision only; then activate manually)                                                              |
| Laptop approve | `zoa approve <deployment>/<request-id>` — required when effective approval is not `none` (today: auto-approve on create when `none`). |

## Planned (workflow epic)

### `ZOA_ENVIRONMENT`

API Lambda will receive tier from deploy config (`ephemeral`, `integration`, `stage`, `production`). Used to merge resource defaults with per-environment overrides (tighten in prod; optional relax rules in dev — TBD).

### Effective approval (gist shape)

```yaml
approval: none
# or
approval:
  min_count: 1
  ttl: 4h
  approver:
    not_requester: true
    any_group: ["…"]
```

Shared evaluation for TA and break-glass: Rego + approval records (LDAP snapshot at approve time). BG binds to `requestId` + grant window + creator task; TA binds to `executionId` (or pre-dispatch request).

### Open questions

1. Per-environment override vs dedicated test action/scope for approval CI on shared ephemeral.
2. Approvals storage: shared table vs fields on execution/break-glass rows for the first multi-approver release.

## Break-glass row: `status` vs `approval` (implemented)

Profile catalog policy (`authorization.approval`: `none`, `manual`, …) lives in **`pkg/breakglass`** and `zoa breakglass describe <profile>` — it is **not** copied onto each request row.

Each **request row** stores two axes:

| Field      | Meaning                                        | Values                                   | Notes                                                                                                                                                                             |
| ---------- | ---------------------------------------------- | ---------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `status`   | **Lifecycle** (grant request, session-like)    | `pending`, `active`, `expired`, `denied` | Parallel to boundary sessions (`creating`/`active`/…) and TA run lifecycle — **not** the peer decision. Worker lifecycle reconcile and `target-status-index` use this field only. |
| `approval` | **Workflow outcome** (frozen for audit/filter) | `pending`, `approved`, `rejected`        | Never becomes `expired`. Filter “all approved requests” uses **`approval=approved`** even when `status=expired`.                                                                  |

**Invariants**

| Rule                          | Meaning                                                                                                             |
| ----------------------------- | ------------------------------------------------------------------------------------------------------------------- |
| Activate                      | `approval=approved` **and** `status=active` **and** `now < grant_expires_at` **and** same `operator` as the request |
| Reject                        | `approval=rejected`, `status=denied` — never `active` or `expired`                                                  |
| Grant timeout                 | `status=expired`, `approval` unchanged (typically still `approved`)                                                 |
| Request timeout (no decision) | `status=expired`, `approval` often still `pending`                                                                  |

Shared timestamps (break-glass today; **same shape planned for TA** when the workflow epic lands):

| Field                      | When set                                                          |
| -------------------------- | ----------------------------------------------------------------- |
| `created_at`               | Create                                                            |
| `request_expires_at`       | Create (peer window)                                              |
| `grant_expires_at`         | Peer or auto approve                                              |
| `decided_at`, `decided_by` | Peer approve/reject only (empty for catalog `none` auto path)     |
| `expired_at`               | Worker reconcile when past TTL moves `status` → `expired`         |
| `activate_events[]`        | Each successful `POST …/activate` (`at`, `task_id`, `session_id`) |
| `decision_note`            | Peer approve/reject when required                                 |

### Expiry (time vs HTTP activate vs worker reconcile)

- **Clock:** `request_expires_at` ends the pending window; `grant_expires_at` ends the active grant window. Credentials have a separate shorter TTL per activate (see [break-glass execution](../break-glass/execution.md)).
- **Activate HTTP** (`POST /breakglass/requests/{id}/activate`): enforces the grant clock — rejects if `now` is past `grant_expires_at` (`grant_expired`), if `status` ≠ `active` (`grant_not_active`), `approval` ≠ `approved` (`not_approved`), or **operator** does not match. Each success appends an `activate_events` entry. Request-time `req_*` fields are create provenance only.
- **Worker** (`breakglassExpireGrants` in `pkg/scheduler/breakglass_gc.go`, ~1m + 5m GC — [worker routes](worker-routes.md)): **does not extend or shorten the grant**; when timestamps are already past, moves `pending`/`active` rows to `status=expired` and sets `expired_at` so list/history matches reality. Does **not** change `approval` or `decided_*`. **`breakglassGarbageCollect`** then removes kube RBAC for expired grants.
- **Create HTTP** (`POST /breakglass/requests`): if the same `operator` already has an **approved active** grant for the same `profile` and `target_cluster` with `grant_expires_at` still in the future, returns **409** `grant_already_active` with `request_id` and a hint to `zoa breakglass activate <id>`.

Example after grant timeout:

```text
status=expired, approval=approved, decided_by=<peer>, expired_at=<worker>
```

DynamoDB: same table and GSIs; only string values written to `status` and `targetStatusKey` prefixes change (`active#…` instead of `approved#…`). New ephemeral regions need no Terraform change.

### List / history filters (API + CLI)

`date-bucket-index` scopes time by **`created_at`** (`--since`). Additional query params:

- `status` — lifecycle
- `approval` — workflow outcome
- `decided_by` — peer actor
- `decided_since` — post-filter on `decided_at`

CLI: `zoa breakglass list` (mine, not audited) and `zoa breakglass history` (all operators, audited) with `--profile`, `--status`, `--approval`, `--decided-by`, `--decided-since`, optional `--target` / `-t` (same as `zoa runs`; default lists all targets in the deployment table).

### Trusted Actions (future)

When the workflow epic lands, **execution rows** get the same split as break-glass (not a rename of `status` into `approval`):

| Field                      | TA meaning                                                                                                  |
| -------------------------- | ----------------------------------------------------------------------------------------------------------- |
| `status`                   | **Run lifecycle only** — `dispatched`, `succeeded`, `failed`, `timed_out`, … **Not** `pending_approval`.    |
| `approval`                 | **Peer workflow** — `pending`, `approved`, `rejected` (same vocabulary as break-glass; never `expired`).    |
| `decided_at`, `decided_by` | Set on peer approve/reject; empty for catalog `none` auto path (audit may still record synthetic approver). |

**Do not** model “waiting for peer” as `status=pending_approval` on executions. That value exists today on `store.Status` for early sketches only; new TA workflow code should use **`approval=pending`** while `status` stays in the run lifecycle (e.g. hold dispatch until `approval=approved`, or a dedicated pre-dispatch status agreed in the epic — not `pending_approval`).

List/history UX mirrors break-glass:

- **`zoa runs`** (and `-o wide`): **STATUS** = run lifecycle; **APPROVAL** + **DECIDED_*** = peer columns; filters `--status`, `--approval`, `--decided-by`, `--decided-since`.
- Catalog `authorization.approval` on each action stays in `pkg/actions` / describe; **not** copied onto every execution row.

Until the workflow epic, TA rows keep a single lifecycle `status`; only break-glass ships the split.

### HTTP errors (operator-facing)

Do not duplicate per-route tables here — the **canonical matrix** lives in [API reference — break-glass HTTP errors](reference/api-reference.md#break-glass-http-errors) (create, activate, approve/reject). Common mistakes: **`target_mismatch`** (activate RC grant from MC boundary), **`grant_already_active`** (open a second request instead of re-activating), **`grant_too_short`** (grant nearly expired — request a fresh profile grant).

## Code map

| Location                         | Role                                               |
| -------------------------------- | -------------------------------------------------- |
| `pkg/actions`                    | TA `Authorization.Approval`                        |
| `pkg/breakglass/approval.go`     | `NeedsApproval` (`approval != "none"`)             |
| `pkg/api/dispatch.go`            | TA create (workflow hook TBD)                      |
| `pkg/api/breakglass_workflow.go` | Approve on create when catalog skips peer workflow |
| `pkg/api/breakglass_service.go`  | Peer approve / reject                              |
| `pkg/api/breakglass_approval.go` | HTTP approve/reject (BG, then TA)                  |
| `pkg/store/breakglass.go`        | BG status + expiry GSIs                            |
