# ZOA approval workflow (Trusted Actions + break-glass)

Design and behavior for **peer approval** on TAs and break-glass. Target architecture: [ZOA Trusted Actions Authorization (gist)](https://gist.github.com/jmelis/cf4d564ff34909f208557315fd71eed0) (OPA/Rego, approval records, Rover snapshots).

## Operational status

| Layer                           | Today                                                                                                                                                                                                                                                                     |
| ------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Operator experience**         | Break-glass profiles and TA **`reboot_rds_instance`** declare peer `authorization` inline; other TAs use `approval: "none"`. Peer workflow is end-to-end: pillar HTTP routes, CLI, Worker expire, Terraform `ZOA_ENVIRONMENT` / directory env on **Access + API**.        |
| **Peer workflow (implemented)** | Create → peer **approve/reject** (no TA/BG execution). **Operator-only** mutating step: BG **`activate`**, TA **`zoa action run <uuid>`** on API. Worker **`expireApprovalExecutions`** only (windows end → `status=expired`); Worker **never** dispatches after approve. |
| **Follow-ups**                  | Observability metrics/alerts, dedicated peer-path e2e, IC-backed directory provider. Catalog uses `checks`; directory today is S3 `directory.json` from **rosa-seaplane-internal**.                                                                                       |

## Decisions (implemented baseline)

1. **Single vocabulary for “no workflow”:** `authorization.approval: "none"` — same field name in `pkg/actions` (TAs) and `pkg/breakglass` (break-glass profiles).
2. **Catalog:** Each TA and break-glass profile sets **`authorization` explicitly** in Go (`approval`, `request_hours`, and `grant_hours` or `dispatch_hours`). Peer workflow uses **`checks`** (`directory`, `title`, `title_level`, `root_chain`, `country`); IC floors come from Lambda **`ZOA_APPROVAL_TITLE_MIN_LEVEL_*`** (defaults **`principal`/`principal`**; ephemeral **`associate`/`associate`**).
3. **No auto-approve on create** and no deployment-wide approval bypass env var.
4. **Break-glass create** always starts `status=pending`, `approval=pending` when the profile’s `approval` is a peer object; **`approval: none`** is the TA fast path only (not used on shipped BG profiles). After peer approve: **`approval=approved`**, **`status=pending`** until **`activate`**.
5. **Peer approve/reject:** pillar HTTP routes only (shared `/approve/{id}` removed). See [HTTP surfaces](#http-surfaces).
6. **`environment_short`** in each `config/<env>/defaults.yaml` (internal-style tier: `int`, `stage`, `eph-dev`, `eph-ci`) flows like **`deployment_name`**: render → pipeline `terraform.json` → Terraform → Lambda **`ZOA_ENVIRONMENT`** and SSM **`environment`** beside **`deployment_name`**. RC Terraform **output** `environment_short`; e2e/ephemeral maps it to **`ZOA_ENVIRONMENT`** (same pattern as `deployment_name` → `ZOA_DEPLOYMENT_NAME`). Pipeline **`environment`** (`integration`, `stage`, …) stays the platform directory name only.
7. **Future strictness** is expressed as an **approval object** (`min_count`, `approver`, `ttl`, …) per the gist — not as named tiers on metadata.

## Policy by tier (interim S3 directory)

Until Identity Center backs the directory, **who may approve** is gated by catalog **`checks`** × Lambda **`ZOA_APPROVAL_ENFORCE_REVIEWER_*`** (from **`config/`** → pipeline `terraform.json` → Terraform on Access/API). **`ZOA_ENVIRONMENT`** is metadata only (short tier label on Lambdas/SSM); it does **not** select enforce flags. The **requester/operator** is not validated against `directory.json` — only the **reviewer** on approve/reject.

### Defaults by platform environment (config inheritance)

| Platform env (`config/<env>/defaults.yaml`) | Self-approve (humans)                            | `zoa_approval_enforce_reviewer_*`                         |
| ------------------------------------------- | ------------------------------------------------ | --------------------------------------------------------- |
| `ephemeral` (eph-dev and eph-ci pools)      | `allow_self_approval: true`                      | directory, root_chain, title **false**; country **false** |
| `integration`                               | `true`                                           | directory, root_chain, title **true**; country **false**  |
| `stage`                                     | `false` (root defaults; stage does not override) | directory, root_chain, title **true**; country **false**  |

SSOT: `rosa-hyperfleet/config/defaults.yaml` + env overrides; rendered into `deploy/.../pipeline-*-inputs/terraform.json` and exported as `TF_VAR_*` in `provision-infra-rc.sh` / `provision-infra-mc.sh`.

### Catalog `checks` × env

Effective check = **catalog bool** ∧ **tier `ENFORCE_REVIEWER_*`** (and for country, non-empty `ZOA_APPROVAL_REQUIRED_COUNTRY` when wired).

| Catalog field                                   | Lambda env (homonym)                                                                                                                                                                                                                                                                             |
| ----------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `directory`                                     | `ZOA_APPROVAL_ENFORCE_REVIEWER_DIRECTORY`                                                                                                                                                                                                                                                        |
| `title` + `title_level` (`default` \| `strict`) | Effective only when **`checks.title`** ∧ **`ZOA_APPROVAL_ENFORCE_REVIEWER_TITLE`**: then `title_level` selects `ZOA_APPROVAL_TITLE_MIN_LEVEL_DEFAULT` or `ZOA_APPROVAL_TITLE_MIN_LEVEL_STRICT` (`zoa_approval_title_min_level_default` / `zoa_approval_title_min_level_strict` in pipeline JSON) |
| `root_chain`                                    | `ZOA_APPROVAL_ENFORCE_REVIEWER_ROOT_CHAIN`                                                                                                                                                                                                                                                       |
| `country`                                       | `ZOA_APPROVAL_ENFORCE_REVIEWER_COUNTRY` + `ZOA_APPROVAL_REQUIRED_COUNTRY`                                                                                                                                                                                                                        |

**Title floor bands:** apply only when **`checks.title`** and **`ZOA_APPROVAL_ENFORCE_REVIEWER_TITLE`** are both true; then `title_level` picks `ZOA_APPROVAL_TITLE_MIN_LEVEL_DEFAULT` (`default`) or `ZOA_APPROVAL_TITLE_MIN_LEVEL_STRICT` (`strict`). That env string is one **band** or comma-separated list → `peer.required_title` in Rego (`pkg/approval/rego/policy.rego`). Allowed bands: `associate` (substring on reviewer title), `standard` (exact `Software Engineer` / `Site Reliability Engineer` / `Quality Engineer` only), `senior`, `principal`, `senior_principal`, `distinguished`, `senior_distinguished` (higher ranks count for lower floors; Go normalizes `senior-principal` / `senior-distinguished`). Deployed examples: ephemeral `associate`/`associate`, integration/stage `principal`/`principal`; if env unset, both default to `principal` in `pkg/config`.

Also: `ZOA_APPROVAL_ALLOW_SELF_APPROVAL` (humans only) — Go allows **`reviewer == operator`** to reach Rego; it does **not** disable `ENFORCE_REVIEWER_*`. On self, Rego still evaluates directory/title/root_chain/country when each catalog check ∧ env gate is active (same as peer, with self title rules in `title_satisfies_peer(..., true)`). `ZOA_APPROVAL_E2E_OPERATOR_UIDS` — listed CI uids: **only** when `reviewer == operator`, Go **fast-path allow** before Rego (skips all enforce checks even when flags are on); **does not** bypass when that uid approves another operator's row. `ZOA_APPROVAL_DIRECTORY_*`, `ZOA_APPROVAL_ROOT_APPROVER_UIDS` (central SSM).

Implementation: `pkg/approval` (`ResolvePeerPolicy`, `buildPolicyInput`, embedded `rego/policy.rego`).

## HTTP surfaces

Pillar-specific routes — handlers never probe tables by UUID alone.

| Pillar         | Approve                                          | Reject          | Dispatch / activate                                                                            |
| -------------- | ------------------------------------------------ | --------------- | ---------------------------------------------------------------------------------------------- |
| Break-glass    | `POST /api/v0/breakglass/requests/{id}/approve`  | `POST …/reject` | `POST …/activate` (operator, boundary API)                                                     |
| Trusted Action | `POST /api/v0/trusted-actions/runs/{id}/approve` | `POST …/reject` | `POST /api/v0/trusted-actions/runs/{id}/dispatch` or `POST /api/v0/trusted-actions/{uuid}/run` |

**Access** (laptop) uses compound **`{deployment}/{id}`** for routing on break-glass and TA approve/reject when `EXECUTION_TABLE` is wired.

## CLI

| Where         | Talks to          | ID / routing                                                                                                                                                                                                                                                             |
| ------------- | ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **Laptop**    | **Access** Lambda | **`zoa action history` / `zoa breakglass history`** (peers, fleet-wide e.g. `--approval pending`); **`zoa action list` / `zoa breakglass list`** (operator’s own rows, e.g. while waiting for approve outside boundary); **`approve`/`reject`** with `<deployment>/<id>` |
| **Boundary**  | **API** Lambda    | `zoa breakglass approve/reject <request-id>`; `zoa action approve/reject <execution-id>`; **`zoa action run <execution-uuid>`** dispatches after approve                                                                                                                 |
| **TA create** | API               | `zoa action run <action>` — peer path returns **201** with `approval_required`; no dispatch until approve + second run                                                                                                                                                   |

**Rationale:** `deployment/` is an **Access routing key**, not part of the grant identity. Inside ECS boundary, `ZOA_API_URL` already scopes the target VPC; forcing `deployment/request-id` on approve would duplicate session metadata and invite mistakes.

**Laptop Access routing:** Central SSM `/zoa/deployments/<name>` → Access Function URL + invoker role. Use positional **`[deployment]`** on **`zoa action list|history`** and **`zoa breakglass list|history`** (optional inside boundary when `ZOA_API_URL` is set); or **`ZOA_DEPLOYMENT_NAME`** / **`--deployment`**. **`approve`/`reject`** embed deployment in **`{deployment}/{id}`**. Session commands always require positional `<deployment>` (Access-only).

## Manual test runbook (ephemeral → enforced)

Use this after deploying a ZOA build that includes Access **list/history** routes. Observability metrics and automated peer e2e are out of scope here.

### A — Workflow only (no `directory.json` enforcement)

Ephemeral **stock** defaults: `zoa_approval_enforce_reviewer_*: false`, `allow_self_approval: true` — tier gates off so Rego skips checks regardless of catalog. When **`zoa_approval_enforce_reviewer_*: true`** (dev testing), catalog `checks.*` ∧ env gates apply for **self and peer**; only **`ZOA_APPROVAL_E2E_OPERATOR_UIDS`** self bypasses checks in Go.

1. **Boundary (RC):** `zoa action run reboot_rds_instance --name <id> --reason TICKET --dry-run` → **201**, `approval_required`, execution uuid.
2. **Laptop:** `zoa action history <deployment> --approval pending` → row visible (fleet view).
3. **Laptop:** `zoa action approve <deployment>/<uuid>` → `approval=approved`.
4. **Boundary:** `zoa action run <uuid>` → dispatch; with **`--dry-run`** the executed action is **`describe_rds_instance`** (read IAM path), not reboot.
5. **Laptop:** `zoa action list <deployment> --approval pending` while waiting (operator-owned rows).
6. Repeat **break-glass:** `request` → `breakglass history <deployment>` → `approve` → boundary **`activate`**.

To simulate two people in dev, use different AWS profiles whose **role session name** maps to different operator uids (ephemeral-only convenience; production uses real peer identity + directory when enforcement is on).

### B — Turn on enforcement (integration / stage style)

1. Deploy with `zoa_approval_enforce_reviewer_directory` (and title/root) **true**.
2. Ensure `directory.json` in the central bucket contains reviewer uids and manager chain.
3. Approve with a uid **not** in the snapshot → expect deny from Rego.
4. Approve with a valid peer → success.

`ZOA_APPROVAL_REQUIRED_COUNTRY` / catalog `checks.country` remain future optional; today country checks are off in config and Terraform does not wire `REQUIRED_COUNTRY` yet.

### C — What Access deliberately omits on laptop

Peers get **history/list** tables only. No **`action get`**, **output**, **logs**, or **download** on Access — review and approve/reject without pulling execution artifacts to the laptop.

## Behavior in production today

### Trusted Actions

- Most actions: `authorization.approval: "none"` with **`request_hours` / `dispatch_hours` = 0**.
- **`reboot_rds_instance`**: write, peer object + `request_hours: 24`, `dispatch_hours: 4` (reference for other write TAs).
- Peer path: first `zoa action run` creates row (`approval=pending`, no dispatch); after approve, operator runs `zoa action run <execution-uuid>`.

### Break-glass

- All shipped profiles: peer object in `authorization.approval` plus **`request_hours`** / **`grant_hours`** per profile (e.g. elevated → shorter `grant_hours`).
- Create: `POST /breakglass/{profile}/requests` → `status=pending`, `approval=pending` until peer approve; then activate.
- **Three-step UX (always):** request (boundary) → approve (peer / auto when `none`) → **`zoa breakglass activate <id>`** (operator, boundary). CLI **`--wait-approval`** on `request` / `get` polls the **approval** column until **approved**, **rejected**, or request **expired**, prints **`✓`/`✗` + elapsed** on stderr and **metadata on stdout**; it **never** calls activate. (Flag **`--wait`** is deprecated — alias with warning.)
- **Task binding:** only the **same boundary ECS task** that created the request may call `POST …/requests/{id}/activate`. Stored `creatorTaskId` is the full **32-character ECS task id** from the boundary task role session name.

### Operators

| Surface        | Flow                                                                                                                                             |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------ |
| TA             | `zoa action run … --reason TICKET`                                                                                                               |
| Break-glass    | `zoa breakglass request <profile> --reason TICKET` → peer `zoa breakglass approve …` when needed → **`zoa breakglass activate <id>`** (explicit) |
| Track approval | `zoa breakglass get <id> --wait-approval` or `zoa action get <id> --wait-approval` (peer decision only; then activate/dispatch manually)         |
| Laptop approve | `zoa breakglass approve <deployment>/<request-id>` when catalog requires peer workflow.                                                          |

## Future (gist / multi-approver — not v1)

v1 peer workflow is **shipped** (`checks`, single reviewer, S3 directory). The sections below describe **target authZ** from the gist, not current catalog wire format.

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

Shared timestamps on break-glass rows; **TA execution rows use the same fields** (see [Trusted Actions (peer workflow)](#trusted-actions-peer-workflow) below):

| Field                     | When set                                                          |
| ------------------------- | ----------------------------------------------------------------- |
| `created_at`              | Create                                                            |
| `request_expires_at`      | Create (peer window)                                              |
| `grant_expires_at`        | Peer or auto approve                                              |
| `reviewed_at`, `reviewer` | Peer approve/reject only (no comment field on approve/reject)     |
| `expired_at`              | Worker reconcile when past TTL moves `status` → `expired`         |
| `activate_events[]`       | Each successful `POST …/activate` (`at`, `task_id`, `session_id`) |

### Expiry (time vs HTTP activate vs worker reconcile)

- **Clock:** `request_expires_at` ends the pending window; `grant_expires_at` ends the active grant window. Credentials have a separate shorter TTL per activate (see [break-glass execution](../break-glass/execution.md)).
- **Activate HTTP** (`POST /breakglass/requests/{id}/activate`): enforces the grant clock — rejects if `now` is past `grant_expires_at` (`grant_expired`), if `status` ≠ `active` (`grant_not_active`), `approval` ≠ `approved` (`not_approved`), or **operator** does not match. Each success appends an `activate_events` entry. Request-time `req_*` fields are create provenance only.
- **Worker** (`expireApprovalBreakglass` in `pkg/scheduler/breakglass_expire.go`, ~1m + 5m GC — [worker routes](worker-routes.md)): **does not extend or shorten the grant**; when timestamps are already past, moves `pending`/`active` rows to `status=expired` and sets `expired_at` so list/history matches reality. Does **not** change `approval` or `reviewer`/`reviewed_at`. **`garbageCollectBreakglass`** then removes kube RBAC for expired grants.
- **Create HTTP** (`POST /breakglass/{profile}/requests`): if the same `operator` already has an **approved active** grant for the same `profile` and `target_cluster` with `grant_expires_at` still in the future, returns **409** `grant_already_active` with `request_id` and a hint to `zoa breakglass activate <id>`.

Example after grant timeout:

```text
status=expired, approval=approved, reviewer=<peer>, expired_at=<worker>
```

DynamoDB: same table and GSIs; only string values written to `status` and `targetStatusKey` prefixes change (`active#…` instead of `approved#…`). New ephemeral regions need no Terraform change.

### List / history filters (API + CLI)

`date-bucket-index` scopes time by **`created_at`** (`--since`). Additional query params:

- `status` — lifecycle
- `approval` — workflow outcome
- `reviewer` — peer actor
- `reviewed_since` — post-filter on `reviewed_at` (when exposed on list)

CLI: `zoa breakglass list` (mine, not audited) and `zoa breakglass history` (all operators, audited) with `--profile`, `--status`, `--approval`, `--reviewer`, `--reviewed-since`, optional `--target` / `-t` (same as `zoa action history`; default lists all targets in the deployment table).

### Trusted Actions (peer workflow)

**Execution rows** use the same **`status` vs `approval` split** as break-glass:

| Field                     | TA meaning                                                                                                                            |
| ------------------------- | ------------------------------------------------------------------------------------------------------------------------------------- |
| `status`                  | **Run lifecycle** — `pending` (pre-dispatch peer windows), then `dispatched`, `succeeded`, `failed`, `timed_out`, `expired`, …        |
| `approval`                | **Peer outcome** — `none`, `pending`, `approved`, `rejected` (never `expired`; query `approval=approved` even when `status=expired`). |
| `reviewed_at`, `reviewer` | Set on peer approve/reject.                                                                                                           |
| `request_expires_at`      | Create — max time in `approval=pending` for peers to decide.                                                                          |
| `dispatch_expires_at`     | After approve — max time to **`zoa action run <uuid>`** once.                                                                         |

**Worker** (`expireApprovalExecutions` — [worker routes](worker-routes.md)): when clocks are past, moves row to **`status=expired`** only. **Never** calls `dispatchExecution` or starts sync/async TA work; the **requesting operator** must run **`zoa action run <uuid>`** on the API.

Use **`approval=pending`** with lifecycle **`status=pending`** until dispatch (not a separate `pending_approval` lifecycle value).

- **`zoa action history`** (and `-o wide`): **STATUS** = run lifecycle; **APPROVAL** + reviewer/reviewed columns; filters `--status`, `--approval`, `--reviewer`, `--reviewed-since`.
- Catalog `authorization.approval` stays in `pkg/actions` / describe.

### HTTP errors (operator-facing)

Do not duplicate per-route tables here — the **canonical matrix** lives in [API reference — break-glass HTTP errors](reference/api-reference.md#break-glass-http-errors) (create, activate, approve/reject). Common mistakes: **`target_mismatch`** (activate RC grant from MC boundary), **`grant_already_active`** (open a second request instead of re-activating), **`grant_too_short`** (grant nearly expired — request a fresh profile grant).

## Worker approval expiry (TA + break-glass)

Both pillars share the same reconciler recipe (GSI by target + status → **approval window cutoff** → `status=expired`). Dynamo field names align: `request_expires_at`, peer `approval`, then either TA **`dispatch_expires_at`** or break-glass **`grant_expires_at`**.

| Pillar         | Entrypoint                 | Cutoff helper                    | Per-row helper                     |
| -------------- | -------------------------- | -------------------------------- | ---------------------------------- |
| Trusted Action | `expireApprovalExecutions` | `approvalWindowCutoffExecution`  | `expireApprovalExecutionIfNeeded`  |
| Break-glass    | `expireApprovalBreakglass` | `approvalWindowCutoffBreakglass` | `expireApprovalBreakglassIfNeeded` |

Shared: `expire_clock.go` (`approvalWindowCutoffPassed`, `approvalWindowExpiredAt`), worker phase **`expire_approval`** for both pillars. Pillar-specific differences stay in the cutoff helpers (TA scans only `status=pending`; break-glass also `active`; metadata key `completed_at` vs `expired_at`).

Post-expiry hygiene mirrors TA naming in `gc.go`: **`garbageCollectBreakglass`** / **`orphanGCBreakglass`** (break-glass) vs **`garbageCollect`** / **`orphanGC`** (TA).

## Code map

| Location                             | Role                                                |
| ------------------------------------ | --------------------------------------------------- |
| `pkg/actions`                        | TA `Authorization.Approval`                         |
| `pkg/approval/`                      | Directory load, Rego, `Engine`, `ResolvePeerPolicy` |
| `pkg/breakglass/approval.go`         | BG catalog peer helpers                             |
| `pkg/api/action_run.go`              | TA create + dispatch (`run <uuid>`)                 |
| `pkg/scheduler/execution_expire.go`  | TA peer/dispatch window expiry on Worker            |
| `pkg/scheduler/breakglass_expire.go` | BG peer/grant window expiry on Worker               |
| `pkg/scheduler/expire_clock.go`      | Shared RFC3339 cutoff helpers (TA + BG expire)      |
| `pkg/api/execution_service.go`       | TA approve/reject service                           |
| `pkg/api/breakglass_service.go`      | Peer approve / reject                               |
| `pkg/api/breakglass_approval.go`     | HTTP approve/reject (BG, then TA)                   |
| `pkg/store/breakglass.go`            | BG status + expiry GSIs                             |
