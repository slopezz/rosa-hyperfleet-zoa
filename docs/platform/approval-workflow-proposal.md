# ZOA approval workflow — implementation proposal

| Field            | Value                                                                                                                                      |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| **Status**       | Proposal (engineering epic — not implemented)                                                                                              |
| **Last updated** | 2025-12-15                                                                                                                                 |
| **Related**      | [Approval workflow (today)](approval-workflow.md) · [Gist (target authZ)](https://gist.github.com/jmelis/cf4d564ff34909f208557315fd71eed0) |

This document captures **decisions we want to make** and **a direction for implementation**. It supplements [approval-workflow.md](approval-workflow.md), which describes what is already in the tree. Nothing here is a frozen contract until the epic lands and docs are updated accordingly.

## Goals

1. **One shared approval model** for Trusted Actions (TA) and break-glass — same vocabulary, shared library code, aligned Dynamo columns where rows represent approvable work.
2. **Peer approval** when catalog metadata requires it (`authorization.approval` ≠ `"none"`), with **identity from SigV4 / SAML** (operator UID), never from an untrusted client field.
3. **Explicit human steps** — approving a request must **not** auto-run the underlying operation (TA dispatch or break-glass activate). The requester chooses **when** to execute after approval (break-glass already does this with `activate`; TA must gain an equivalent).
4. **Usable laptop and boundary paths** — approvers on the laptop talk to **Access**; approvers inside a boundary talk to **API** for that deployment. Routing must be **obvious from the CLI**, not table probing by UUID.
5. **Interim org data without IAM Identity Center** — a **minimal, environment-scoped** employee snapshot for approver eligibility until IdC/Rover integration is available.

## Non-goals (initial epic)

- Web UI, notification platform, or chat bot as authorization.
- Global Red Hat employee directory.
- IAM Identity Center as a hard dependency (keep a pluggable **directory provider** interface).
- Auto-executing TA or break-glass on approve (see [Execution after approval](#execution-after-approval)).

## Current baseline (code)

| Area                | Today                                                                                                                                                      |
| ------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Catalog             | All shipped TA and break-glass profiles use `authorization.approval: "none"`.                                                                              |
| Break-glass rows    | Split **`status`** (lifecycle) and **`approval`** (peer outcome). Create may auto-approve when catalog is `none`.                                          |
| Break-glass UX      | **Three steps:** `request` → (peer or auto) approve → **`activate`** (always explicit).                                                                    |
| TA rows             | Single lifecycle `status`; no `approval` column yet; dispatch is not approval-gated.                                                                       |
| HTTP approve/reject | Shared `POST /api/v0/approve/{id}` and `/reject/{id}` on Access and API — **provisional**: probes break-glass table, then executions (TA returns **501**). |
| Laptop CLI          | `zoa approve <deployment>/<request-id>` / `zoa reject …` → Access (compound id for deployment routing only).                                               |
| Identity            | Operator from authenticated principal ([identity bridge](identity-bridge.md) on API; Access uses STS session name / ARN tail).                             |

We intend to **replace** provisional UUID probing with **pillar-explicit** routing (CLI + HTTP).

## Interim employee directory (no Identity Center yet)

### Role of the snapshot

| Concern             | Source                                                                                                                    |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| **Who is calling**  | Red Hat SAML / STS (`operator` = UID segment on caller ARN) — **not** the JSON file.                                      |
| **Who may approve** | Policy evaluated against the **directory snapshot** (membership, manager chain, `not_requester`, optional country rules). |

The snapshot is **organizational policy input**, not authentication.

### Data minimization (proposed v1 fields)

| Field     | Required | Notes                                                                                      |
| --------- | -------- | ------------------------------------------------------------------------------------------ |
| `uid`     | yes      | Same stable id as ZOA `operator`.                                                          |
| `manager` | yes      | UID of manager; used to resolve hierarchy under configured roots.                          |
| `country` | optional | Only if we enable country rules in v1; else omit.                                          |
| `title`   | defer    | Prefer HR `title` only if policy needs IC vs manager; hierarchy may suffice via `manager`. |

No email in the object. Roster scope: **current ROSA / Seaplane operators** (exact team list owned by engineering + published process).

**Fail closed:** missing UID, broken manager chain, unreadable snapshot, or snapshot older than max age → **deny** approval (do not guess).

### Storage and provisioning (direction)

| Piece            | Proposal                                                                                                                                                         |
| ---------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Object**       | Single JSON document per environment (e.g. `employee-directory.json`).                                                                                           |
| **Bucket**       | Private S3 in the environment **central** AWS account; provisioned via **rosa-seaplane-internal** (Terragrunt), same ownership model as other central resources. |
| **Encryption**   | S3 default encryption at rest; bucket policy + IAM least privilege for ZOA Lambda roles only.                                                                    |
| **Freshness**    | Use S3 `LastModified` (or explicit object metadata `published-at` if we replicate); deny if older than configured max age + alert.                               |
| **No app cache** | v1: `GetObject` on each approval that needs directory data (low volume). Revisit only if metrics justify it.                                                     |

### SSM vs S3 (how ZOA discovers the snapshot)

ZOA already uses **central-account SSM** for deployment discovery (`/zoa/deployments/<name>` written by regional Terraform). The directory should follow a similar **discoverability** pattern without putting large JSON in SSM:

**Proposed pattern (to confirm in internal/terraform review):**

1. Terraform creates the bucket + object placeholder (or CI publishes the object).
2. A **small SSM String parameter** in the central account points at the snapshot, e.g. `/zoa/approval/employee-directory` with JSON:

   ```json
   {
     "bucket": "…",
     "key": "employee-directory.json",
     "schema_version": 1
   }
   ```

3. **Access** Lambda (laptop approve/reject) and **API** Lambda (boundary approve/reject, if we allow it) receive the parameter name via env var; they read S3 at decision time.

RC-account SSM (pipeline inputs under `/infra/…`) is a different contract — used by Tekton/regional provisioning. The approval directory is **central-account, ZOA-consumed**; internal repo still owns the Terraform, analogous to `/zoa/deployments/*`.

**Open:** single central read vs replicating a read-only copy per region; cross-region failover (optional, not v1).

## Shared approval package

Introduce something like **`pkg/approval/`** (name TBD) used by both pillars:

| Responsibility             | Today                                                      | Target                                                 |
| -------------------------- | ---------------------------------------------------------- | ------------------------------------------------------ |
| Peer approve / reject core | `pkg/api/breakglass_workflow.go`, `breakglass_approval.go` | Shared functions + HTTP adapters per pillar            |
| `NeedsApproval` / metadata | `pkg/breakglass/approval.go`, `pkg/actions`                | Thin wrappers; shared `authorization.approval` parsing |
| Policy evaluation          | (future)                                                   | `Directory` interface + Go or embedded OPA             |
| Audit helpers              | scattered                                                  | consistent `decided_by`, snapshot metadata             |

Break-glass-specific **activate** and TA-specific **dispatch** stay in their handlers; only the **decision workflow** is shared.

## Row model and state transitions

### Break-glass (keep; document as reference)

- **`approval`:** `pending` | `approved` | `rejected` (never `expired`).
- **`status`:** lifecycle `pending` → `active` → `expired` | `denied`.
- **Execute:** only via **`activate`** when `approval=approved`, `status=active`, grant not expired.

Remove or gate **`ApproveBreakglassOnCreateWhenNoPeerWorkflow`** for peer-required profiles only; when peers are required, **no** lifecycle transition to `active` on create.

### Trusted Actions (align with break-glass)

Add the same **`approval`** column and peer fields (`decided_at`, `decided_by`, …) on execution rows.

- **Do not** use `status=pending_approval` for “waiting on peers” — use **`approval=pending`** while run lifecycle stays in a pre-dispatch state agreed in the epic (e.g. hold dispatch until approved).
- List/history: mirror break-glass filters (`--approval`, `--decided-by`, …) — already sketched in [approval-workflow.md](approval-workflow.md).

## Execution after approval

**Decision (product/engineering):** approval records a **decision only**. It does not start TA work or break-glass credentials.

| Pillar         | After peer approve                      | Requester explicitly                       |
| -------------- | --------------------------------------- | ------------------------------------------ |
| Break-glass    | `approval=approved`, grant window opens | `zoa breakglass activate <id>` (unchanged) |
| Trusted Action | `approval=approved`                     | **New explicit step** (see below)          |

**Remove** paths that **auto-dispatch** or self-invoke Worker solely because `approval` flipped to `approved`. Rationale: the requester may need to execute at a chosen time; auto-run on approve is surprising and hard to audit operationally.

### TA UX options (pick one in epic — recommendation marked)

When `zoa run` hits an action that requires approval:

1. API returns a **structured error** (e.g. 409 `approval_required`) with body containing request/execution id, deployment, action, target, reason, and a **copy/paste hint** for approvers.
2. Requester waits until `approval=approved` (CLI `--wait` on approval only, not on dispatch).
3. Requester runs an **explicit execute** command — preferred shapes:

| Option              | Command sketch                                                                                                            | Pros                              | Cons                        |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------- | --------------------------------- | --------------------------- |
| **A (recommended)** | `zoa run <action> --execution-id <uuid> --reason …` (re-enters with same id; server verifies approved + unchanged params) | Minimal new verbs; familiar `run` | Must bind params hash to id |
| **B**               | `zoa executions dispatch <id>`                                                                                            | Clear separation                  | New top-level verb          |
| **C**               | `zoa run <action> --apply <uuid>`                                                                                         | Short                             | Overloads `run` flags       |

Break-glass analogue: `request` ≈ create pending work, `activate` ≈ TA explicit dispatch.

## CLI and HTTP routing

### Problems with today’s provisional routing

- Shared `/approve/{uuid}` with **break-glass-first table probe** is fragile (UUID collision theoretically possible; pillar is implicit; integrators cannot rely on probe order).
- Laptop **compound id** today is only `deployment/<uuid>` — it routes Access but does **not** say TA vs break-glass.

### Principles

1. **Pillar is explicit** in laptop compound ids and in HTTP paths (end state).
2. **Deployment prefix** on the laptop is only for **Access routing** (which regional Access URL), same as sessions — not part of the grant’s identity.
3. **Boundary** uses `ZOA_API_URL` — deployment is implicit; ids can be **raw UUID** with pillar on the command or path.
4. **Copy/paste hints** must include a **complete** approve/reject command for laptop **and** boundary contexts.

### Proposed laptop compound id

Extend today’s `deployment/<id>` to **`deployment/<kind>/<id>`**:

| `kind`       | Example compound id                            |
| ------------ | ---------------------------------------------- |
| `breakglass` | `us-east-1-eph-foo/breakglass/550e8400-e29b-…` |
| `execution`  | `us-east-1-eph-foo/execution/550e8400-e29b-…`  |

- Parser: extend `pkg/compoundid` (or add `approvalid` package) — **reject** ambiguous two-segment ids for approve/reject once migrated (sessions may keep `deployment/<session-id>` as today).
- Access handlers validate `kind` and call the correct store — **no probe**.

### Proposed HTTP (end state)

| Pillar      | Approve                                         | Reject          |
| ----------- | ----------------------------------------------- | --------------- |
| Break-glass | `POST /api/v0/breakglass/requests/{id}/approve` | `POST …/reject` |
| Execution   | `POST /api/v0/executions/{id}/approve`          | `POST …/reject` |

Shared `/approve/{id}` may remain as a **deprecated wrapper** during migration.

### Proposed CLI (usability)

| Context  | Break-glass (preferred)                    | TA (preferred)                                                  | Notes                                                           |
| -------- | ------------------------------------------ | --------------------------------------------------------------- | --------------------------------------------------------------- |
| Laptop   | `zoa approve <deployment>/breakglass/<id>` | `zoa approve <deployment>/execution/<id>`                       | Symmetric `reject`. Deployment selects Access endpoint via SSM. |
| Boundary | `zoa breakglass approve <id>`              | `zoa executions approve <id>` (or `zoa run …` subcommand — TBD) | Talks to API; no deployment prefix.                             |

**Alternative:** root `zoa approve --kind breakglass|execution <compound-or-id>` — only if flags improve copy/paste without hurting discoverability. Epic should user-test hints with operators before locking.

### Inspection before approve

| Pillar      | Today / proposed          |
| ----------- | ------------------------- |
| Break-glass | `zoa breakglass get <id>` |
| TA          | `zoa get <execution-id>`  |

No separate `zoa approval show` unless we later unify output — avoid a third command tree unless unified UX wins.

## Authorization policy (open)

v1 rules (example — exact director roots TBD in config):

- Approver UID ∈ snapshot.
- Approver ≠ requester.
- Approver in management hierarchy under configured roots (e.g. two director subtrees).
- Optional `country` rules later.

**Engine:** Go vs embedded OPA/Rego remains open ([approval-workflow.md](approval-workflow.md)). Requirement: **policy behind an interface** either way.

Audit must record **directory snapshot metadata** used for the decision (e.g. S3 `VersionId` / `LastModified`, schema version).

## CI and test identities

| Actor            | Identity                                 | Directory                                                                                                                          |
| ---------------- | ---------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| Human (SAML)     | UID on STS session name                  | In snapshot if they are approvers                                                                                                  |
| Prow / e2e robot | e.g. `seaplane-e2e` or dedicated CI role | **Not** in human roster — use catalog `none`, env overrides, or **two test principals** with distinct session names for peer tests |

Peer-approval e2e needs **two** authenticated principals (requester ≠ approver). That is a **harness** concern, not `ldap.json` in the product path.

## Implementation phases (suggested)

1. **Terraform (internal):** central S3 + SSM pointer + IAM for Access/API; publish process documented.
2. **`pkg/approval`:** extract break-glass peer logic; directory reader + freshness check.
3. **HTTP/CLI:** pillar-explicit routes + compound id v2; deprecate probe.
4. **TA schema:** `approval` column + dispatch gating; remove auto-dispatch on approve.
5. **TA UX:** `approval_required` response + hint + explicit second-step dispatch.
6. **Catalog:** opt-in peer-required profile/action for int/eph; conformance tests update `shippedApproval` constant.
7. **Docs / API reference** sync; retire provisional sections in [approval-workflow.md](approval-workflow.md).

## Open decisions (track in epic)

| #   | Topic                                 | Options / notes                               |
| --- | ------------------------------------- | --------------------------------------------- |
| 1   | Final JSON schema                     | `uid` + `manager` minimum                     |
| 2   | SSM parameter path + env var names    | `/zoa/approval/employee-directory` (proposed) |
| 3   | Max snapshot age                      | SRE-owned threshold + alert                   |
| 4   | Director / hierarchy roots            | Config in Lambda env vs snapshot metadata     |
| 5   | Go vs OPA                             | Interface first                               |
| 6   | TA second-step command                | A / B / C above                               |
| 7   | Boundary TA approve verb              | `executions approve` vs nested under `run`    |
| 8   | Migration from 2-segment compound ids | Dual-parse period?                            |
| 9   | Approval CI on shared ephemeral       | Dedicated test action vs env-only overrides   |
| 10  | Country in v1                         | Likely defer                                  |

## Summary

We can ship peer approval **before Identity Center** by treating a **central, minimal S3 snapshot** plus **SSM indirection** as policy input, while **operator identity stays on SAML/STS**. Shared **`pkg/approval`**, **explicit pillar routing** (no UUID table guessing), and **no auto-execute on approve** align break-glass and TA with an SRE-friendly, copy/paste-driven UX on laptop and boundary.
