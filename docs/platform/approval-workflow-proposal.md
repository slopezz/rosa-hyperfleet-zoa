# ZOA approval workflow — implementation proposal

| Field            | Value                                                                                                                                                                                                                                           |
| ---------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Status**       | Proposal + **interim infra in progress** (static central S3 directory; approval logic in ZOA still epic work)                                                                                                                                   |
| **Last updated** | 2025-12-28                                                                                                                                                                                                                                      |
| **Tracking**     | Jira epic **ROSAENG-60292** (paste from local drafts; not stored in this repo)                                                                                                                                                                  |
| **Related**      | [Approval workflow (today)](approval-workflow.md) · [Gist (target authZ)](https://gist.github.com/jmelis/cf4d564ff34909f208557315fd71eed0) · [ROSAENG-74932](https://redhat.atlassian.net/browse/ROSAENG-74932) (IC operator access — deferred) |

This document captures **decisions we want to make** and **a direction for implementation**. It supplements [approval-workflow.md](approval-workflow.md), which describes what is already in the tree. Nothing here is a frozen contract until the epic lands and docs are updated accordingly.

## Goals

1. **One shared approval model** for Trusted Actions (TA) and break-glass — same vocabulary, shared library code, aligned Dynamo columns where rows represent approvable work.
2. **Peer approval** when catalog metadata requires it (`authorization.approval` ≠ `"none"`), with **identity from SigV4 / SAML** (operator UID), never from an untrusted client field.
3. **Explicit human steps** — approving a request must **not** auto-run the underlying operation (TA dispatch or break-glass activate). The requester chooses **when** to execute after approval (break-glass already does this with `activate`; TA must gain an equivalent).
4. **Usable laptop and boundary paths** — approvers on the laptop talk to **Access**; approvers inside a boundary talk to **API** for that deployment. Routing must be **obvious from the CLI**, not table probing by UUID.
5. **Interim org data without IAM Identity Center** — a **minimal, environment-scoped** employee snapshot for approver eligibility until IdC/Rover integration is available.

## Interim directory bootstrap (explicitly temporary)

This epic **does not** wait on IAM Identity Center. Until IdC is the org source of truth:

| Aspect             | v1 (now)                                                                                                     | Later (IdC)                                                              |
| ------------------ | ------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------ |
| **Purpose**        | Unblock **approval workflow E2E** and `pkg/approval` policy development                                      | Production workforce + hierarchy from IdC/IGA                            |
| **Directory**      | **Static** JSON — **current Seaplane operator team only**, edited by engineers in **rosa-seaplane-internal** | Directory **provider** reads Identity Center (or mapped SCIM attributes) |
| **Automation**     | **None** — no LDAP export jobs, no CI directory sync, no auto-updates from HR                                | IdC/IGA provisioning owns user lifecycle                                 |
| **Storage**        | Private **central** S3 (account-regional): `rosa-seaplane-zoa-approval-directory-<control_account_id>-us-east-1-an` / `directory.json` | Provider implementation detail; S3 path likely retired                   |
| **Handoff**        | Central SSM `/infra/zoa/approval-directory/root_approver_uids` only → seaplane pipelines; bucket/key/region **derived by convention** in Terraform | Same **provider interface** in code; swap backend only                   |
| **SSM `provider`** | `static-s3`                                                                                                  | e.g. `identity_center`                                                   |

The **approval pillar** (CLI routing, Dynamo columns, policy engine, fail-closed checks) is the durable design. The **directory backend** (today: one S3 object) is deliberately the **easy piece to interchange** — keep a small `DirectoryProvider` (or equivalent) boundary in `pkg/approval` so static S3 and future IdC share approve/reject UX.

## Non-goals (initial epic)

- Web UI or separate approval product surface.
- **Approval notifications (v1)** — no Slack, email, or PagerDuty when something waits on peers. The requester asks a colleague out-of-band.
- Global Red Hat employee directory.
- IAM Identity Center as a hard dependency for **approval** (keep a pluggable **directory provider** interface; v1 uses interim static S3 directory).
- **IAM Identity Center for central ZOA operator login** ([ROSAENG-74932](https://redhat.atlassian.net/browse/ROSAENG-74932)) — design started in [this comment](https://redhat.atlassian.net/browse/ROSAENG-74932?focusedCommentId=19738639) and [rosa-enhancements PR #100](https://github.com/openshift-online/rosa-enhancements/pull/100); **not pursuing for now** because it needs **RH IT** (IBM IGA / SCIM), **FinOps / AWS payer account owners** (rh-control, osd-staging-1), org policies, and related security stakeholders — unrelated blocker to shipping peer approval on today’s SAML/`rh-aws-saml-login` path.
- Auto-executing TA or break-glass on approve (see [Execution after approval](#execution-after-approval)).

## Product decisions (2025-12-18)

| Topic                    | Decision                                                                                                                                                                                                                                                                                                                                                                                                                |
| ------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Approver UX**          | When create/run returns **approval required**, the API includes a **copy-paste hint** — a ready-made CLI line. **Primary path:** laptop → **Access** (`zoa action approve <deployment>/<execution-id>` / `zoa breakglass approve <deployment>/<request-id>`). Boundary → **API** with pillar commands is also supported.                                                                                                |
| **CLI pillars**          | Approve/reject live under **`zoa action …`** and **`zoa breakglass …`** (not root `zoa approve` with a type flag) so Access/API know store and pillar without UUID table probes. **TA pillar shipped on main** (ROSAENG-78404): root **`zoa runs`** is removed — fleet/history use **`zoa action list`** / **`zoa action history`**.                                                                                                                                                      |
| **Access Lambda**        | Today Access owns sessions, targets, and deployments. Extend the **Access route surface** for approve/reject on **both** break-glass and TA (same per-mode allowlisting as existing Access handlers). Most approvers use laptop/Access.                                                                                                                                                                                 |
| **Platform environment** | Seaplane GitOps sets tier per deployment (`eph-dev`, `eph-ci`, `int`, `stage`, `prot`, …). Central-account **deployment/target registry** (SSM) carries **`environment`** per entry. **`session_start`** copies it onto the **session** for policy context. Catalog rules may allow **self-approval** in lower/non-prod tiers and forbid it in production — ephemeral CI can exercise the full flow with one principal. |
| **Audit fields**         | Peer decisions record **`decided_by`**, **`decided_at`**, and directory metadata used at decision time (see shared row model below).                                                                                                                                                                                                                                                                                    |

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

### IAM Identity Center (operator access) — related work, deferred

**Distinct from the approval employee directory:** [ROSAENG-74932](https://redhat.atlassian.net/browse/ROSAENG-74932) and [rosa-enhancements PR #100](https://github.com/openshift-online/rosa-enhancements/pull/100) describe replacing RH SSO / per-central SAML with **rh-control IAM Identity Center**, IBM **IGA → SCIM**, a **ZOA hub** account, and CLI **`zoa --environment`** for workforce central credentials. That thread was opened in [Jira comment 19738639](https://redhat.atlassian.net/browse/ROSAENG-74932?focusedCommentId=19738639) on ROSAENG-74932.

**Status:** exploratory / stakeholder doc only — **we are not merging or executing that path yet.** It depends on other teams (**RH IT**, **AWS payer account owners** on rh-control and osd-staging-1, FinOps SCP inputs, HP Security). **ROSAENG-60292** (peer approval) does **not** wait on IC login landing.

**Implication for approval:** operator identity on the wire remains **`operator` from STS** (today’s SAML session name). The **interim approver snapshot** (Git → central S3) is the v1 policy input for “who may approve.” Later, a **directory provider** could source from IC/IGA instead of static JSON without changing pillar approve/reject UX — same interface as noted in [Jaime’s gist](https://gist.github.com/jmelis/cf4d564ff34909f208557315fd71eed0).

### Role of the snapshot

| Concern             | Source                                                                                                                    |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| **Who is calling**  | Red Hat SAML / STS (`operator` = UID segment on caller ARN) — **not** the JSON file.                                      |
| **Who may approve** | Policy evaluated against the **directory snapshot** (membership, manager chain, `not_requester`, optional country rules). |

The snapshot is **organizational policy input**, not authentication.

### Data minimization (proposed v1 fields)

| Field     | Required      | Notes                                                                                                                                                                                                                                                                        |
| --------- | ------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `uid`     | yes           | Same stable id as ZOA `operator`.                                                                                                                                                                                                                                            |
| `manager` | yes           | UID of manager; used to resolve hierarchy under configured roots.                                                                                                                                                                                                            |
| `country` | optional (v1) | ISO country on directory entries when policy needs it (e.g. `US`, `CA`). **Ship the field in schema** even if v1 policies ignore it — so jurisdiction rules (FedRAMP High US-only approvers, Canada-only paths, etc.) can be turned on without a directory schema migration. |
| `title`   | defer         | Prefer HR `title` only if policy needs IC vs manager; hierarchy may suffice via `manager`.                                                                                                                                                                                   |

No email in the object. Directory scope: **current ROSA / Seaplane operators** (exact team list owned by engineering + published process).

**Fail closed:** missing UID, broken manager chain, or unreadable snapshot → **deny** approval (do not guess). Snapshot **staleness / LastModified gates** are optional (see below); v1 can skip them for a rarely updated static file.

### Where the JSON lives (options)

The directory snapshot is **small and static** for early epics (v1 may have a single management subtree under configured root approvers). Acceptable delivery mechanisms:

| Option                              | Description                                                                                                 | When to use                                     |
| ----------------------------------- | ----------------------------------------------------------------------------------------------------------- | ----------------------------------------------- |
| **A — Git + internal Terraform**    | JSON next to **control-account** module (`zoa-approval-directory/directory.json`); `aws_s3_object` on apply | **v1 (chosen)** — manual Seaplane-team snapshot |
| **B — Manual / out-of-band upload** | Bucket + key only; operators upload object when the directory changes                                       | Avoid for v1 (prefer Git review in internal)    |
| **C — Generated from LDAP**         | Automated export → upload                                                                                   | **Out of scope for v1** — deferred to IdC path  |

We do **not** need DynamoDB, AppConfig, or ElastiCache for the directory. **No application-level cache** in v1 is fine (approval volume is low). **No automated directory updates** in v1 — changes are intentional human edits + internal apply.

### Infrastructure ownership (internal vs rosa-seaplane)

| Repo                       | Owns                                                                                                                                                                                                                               |
| -------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **rosa-seaplane-internal** | Central-account **S3 bucket** (account-regional namespace, private), **hand-maintained** `directory.json`, bucket policy (`*-zoa-lambda` RC+MC; `*-zoa-access-lambda` RC only; plus PrincipalAccount + PrincipalOrgPaths), **central SSM** `/infra/zoa/approval-directory/root_approver_uids` only. |
| **rosa-seaplane**          | RC/MC **runtime only**: pipelines read **root UIDs** from central SSM; bucket coordinates computed in `zoa-lambda` / `zoa-access` (same name formula as internal). Lambda **env vars** `ZOA_APPROVAL_*`. No directory JSON or UID lists in the public repo.                                                     |

**SSM as the handoff (central account, orchestration pipelines):**

Internal does **not** publish directory JSON or root-approver UIDs in the public seaplane repo. Instead:

1. **Internal** `control-account` (per environment) creates the **account-regional** bucket and object, and writes SSM **`root_approver_uids`** only (from `env.hcl`).

2. **RC/MC CodeBuild** (central creds) calls `get_central_ssm_parameter "/infra/zoa/approval-directory/root_approver_uids"`; bucket/key/region are fixed in `zoa-lambda` / `zoa-access` Terraform (`rosa-seaplane-zoa-approval-directory-<central_account_id>-us-east-1-an`, `directory.json`).

3. ZOA Lambdas call **S3 GetObject** on the central bucket at approval time. The JSON body is **not** in SSM.

**Deployment and target registry (central account):** extend each record published to central-account SSM (deployments and targets) with an **`environment`** field using the same tier vocabulary as `ZOA_PLATFORM_ENVIRONMENT`. Access **`session_start`** reads the selected deployment/target and stores **`platform_environment`** on the **session** row (and may inject into the boundary task env). Policy merge uses session environment plus catalog `authorization.approval` — e.g. **allow self-approval** in `eph-dev` / `eph-ci` / other non-prod tiers, **deny** in `prot` — so ephemeral CI can run the full approve flow with one principal without weakening production.

Central-account SSM under `/zoa/deployments/*` remains the **laptop deployment discovery** contract. Approval interim handoff: **`/infra/zoa/approval-directory/root_approver_uids`** only (same central account, us-east-1).

### Cross-account access (central bucket, RC/MC Lambdas)

**Facts today:**

- **Access** Lambda runs in the **RC** account (per regional deployment); laptop approve/reject hits Access.
- **API** Lambda runs in **RC or MC**; boundary approve/reject hits API.
- Approval **rows** live in RC DynamoDB (MC API already uses **cross-account data access** for tables).

The employee snapshot bucket lives in the **central** account (internal-managed). Therefore **RC and MC execution roles** need **`s3:GetObject`** (and `kms:Decrypt` if applicable) on that bucket — cross-account, similar in spirit to MC → RC data access.

**Direction (to detail in internal + seaplane PRs):**

1. Internal **bucket policy** allows `GetObject` for `*-zoa-lambda` in RC+MC accounts and `*-zoa-access-lambda` in RC accounts only, each with PrincipalOrgPaths on the regional OU (from account-minter).
2. Seaplane **Lambda role policies** (or a small **central read role** assumed by Lambda — only if simpler than bucket policy sprawl) grant central S3 read.
3. **Access** and **API** use the **same env vars** for bucket/key so behavior matches.

**Open:** dedicated `zoa-approval-directory-reader` central role vs bucket policy per account; replica bucket / CRR (defer).

### Lambda runtime configuration (env) — interim static-S3 provider

Baked at deploy from **central SSM** (internal `control-account`); **not** loaded per request. **Temporary** until `identity_center` directory provider exists.

| Variable                          | Purpose                                                                           |
| --------------------------------- | --------------------------------------------------------------------------------- |
| `ZOA_APPROVAL_DIRECTORY_BUCKET`   | Central bucket (`rosa-seaplane-zoa-approval-directory-<central_account_id>-us-east-1-an`; region in name — interim reader uses `us-east-1` in code) |
| `ZOA_APPROVAL_DIRECTORY_KEY`      | `directory.json`                                                                  |
| `ZOA_APPROVAL_ROOT_APPROVER_UIDS` | Comma-separated root UIDs (internal `env.hcl` → SSM `root_approver_uids`)         |
| `ZOA_PLATFORM_ENVIRONMENT`        | Platform tier for policy merge (seaplane render; separate from directory backend) |

Directory JSON and root approver UIDs stay in **rosa-seaplane-internal** (S3 + SSM). Public **rosa-seaplane** only threads coordinates into Lambda env. **No automated directory updates** in v1.

**Freshness:** optional `LastModified` gates later; not required for a rarely edited static Seaplane-team file.

## Shared approval package

Introduce something like **`pkg/approval/`** (name TBD) used by both pillars:

| Responsibility             | Today                                                      | Target                                                 |
| -------------------------- | ---------------------------------------------------------- | ------------------------------------------------------ |
| Peer approve / reject core | `pkg/api/breakglass_workflow.go`, `breakglass_approval.go` | Shared functions + HTTP adapters per pillar            |
| `NeedsApproval` / metadata | `pkg/breakglass/approval.go`, `pkg/actions`                | Thin wrappers; shared `authorization.approval` parsing |
| Policy evaluation          | (future)                                                   | `Directory` interface + Go or embedded OPA             |
| Audit helpers              | scattered                                                  | consistent `decided_by`, snapshot metadata             |

Break-glass-specific **activate** and TA-specific **dispatch** stay in their handlers; only the **decision workflow** is shared.

### Environment-specific approval

Approval requirements will be defined in **catalog metadata** (`pkg/actions`, `pkg/breakglass`) and **merged with per-environment overrides** using `ZOA_PLATFORM_ENVIRONMENT`.

We prefer **per-tier granularity** (`eph-dev`, `eph-ci`, `int`, `stage`, `prot`) over a coarse `prot` vs `non-prot` split so each tier can differ — e.g. on **stage**, break-glass **read** profiles might require peer approval while **write** profiles stay `approval: none`.

| Layer    | Source                                     | Example                                                  |
| -------- | ------------------------------------------ | -------------------------------------------------------- |
| Base     | Action / profile code                      | `authorization.approval: none` or peer object in catalog |
| Override | Config keyed by `ZOA_PLATFORM_ENVIRONMENT` | `stage` overrides for `aws_write` break-glass only       |
| Session  | `platform_environment` on session row      | From deployment/target at `session_start`; refines tier  |

**Effective policy** = merge(base, override[env], session context) at create/approve time. Catalog may express rules such as **`not_requester: true`** in production tiers while **`allow_self_approval: true`** (or equivalent) in lower tiers. Overrides live in **rosa-seaplane** `config/` (rendered to Lambda env or a small JSON blob) — not in operator hands.

### Catalog approval policy (peer count, directors, country)

Peer requirements live in **`authorization.approval`** on each TA and break-glass profile (gist shape). The engine must support **all** of the following in metadata — even when v1 catalog entries stay `none` or use only a subset:

| Dimension                  | Meaning                                                                                                                                                                                                                                                                                                  | v1 expectation                                                                                                                    |
| -------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- |
| **`min_count`**            | Number of **distinct** peer approvals required before the row is `approval=approved` (1, 2, …).                                                                                                                                                                                                          | Implement in `pkg/approval` + row tracking (`decided_by` / approval records); first peer-required actions may use `min_count: 1`. |
| **Root approvers**         | Approver must sit in the **management chain** under one or more root UIDs. **`ZOA_APPROVAL_ROOT_APPROVER_UIDS`** (comma-separated, interim). Policy may require approvers under **any** listed root.                                                                                                     | From central SSM via internal `env.hcl`; hierarchy walk uses directory `manager` links.                                           |
| **Country / jurisdiction** | Optional constraints on **requester**, **approver**, or both (directory `country` vs catalog rule such as “approver must be `US`”). Enables scenarios like **US-only approvers** for FedRAMP High or **Canada-only** paths when compliance demands it — exact legal labels TBD with security/compliance. | **Schema and evaluator hooks ready**; **no country gate in shipped catalog until** product/compliance asks for it.                |

Illustrative catalog object (not shipped by default):

```yaml
authorization:
  approval:
    min_count: 2
    ttl: 4h
    approver:
      not_requester: true
      # Future: country_in: ["US"]  # example FedRAMP-oriented gate
      # Future: under_root: true  # implied via ZOA_APPROVAL_ROOT_APPROVER_UIDS + directory manager chain
```

**Distinct approvers:** when `min_count` > 1, the same UID cannot satisfy two slots; audit retains each `decided_by` / timestamp (approval record or repeated fields — implementation detail in core story).

**Rollout (gradual):**

1. **Infra only:** add `ZOA_PLATFORM_ENVIRONMENT` to `zoa-lambda` / `zoa-access` Terraform and CI job env (alongside existing deployment name); wire `eph-dev` / `eph-ci` from `config/ephemeral` `ci` flag; `int`, `stage`, `prot` from each env’s defaults. No behavior change while catalog stays `none`.
2. **ZOA:** read env var in `pkg/approval`; merge overrides when epic enables peer profiles.
3. **Optional SSM:** duplicate environment string under `/infra/zoa/platform-environment` on RC if non-Terraform consumers need it — keep in sync with Lambda env.

CI (Prow / Tekton) today passes deployment identity into e2e; extend the same pipeline inputs to pass **platform environment** so ephemeral CI jobs match `eph-ci` overrides without laptop SAML.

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

**Remove** paths that **auto-dispatch** or self-invoke Worker solely because `approval` flipped to `approved`. Rationale: the requester may choose **when** to run after approval (maintenance window, presence on boundary, etc.); auto-run on approve is surprising operationally — same rationale as break-glass **activate**.

### Remove Worker auto-dispatch (not the whole Worker)

Today’s tree already contains a **planned** path documented in [worker-routes.md](worker-routes.md):

- Reconciler **`dispatchApproved`** scans `EXECUTION_TABLE` for `status=approved`, transitions to `dispatched`, and **self-invokes** Worker with `route=execute`.
- **`runDispatchedExecution`** performs sync/async TA work for that row.

That path exists for a future “approve then Worker runs it” model. **We will not ship that model.**

| Remove / change                                                                               | Keep on Worker                                                                                                      |
| --------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------- |
| **`dispatchApproved`** fan-out and **`route=execute`** self-invoke **for peer-approved rows** | **`pollAsyncJobs`**, **`timeoutDispatched`**, TA/BG **GC**, **reaper**, break-glass expire                          |
| Using lifecycle `status=approved` as a queue for automatic execution                          | `execute` route only if we still need it for non-approval paths (likely **delete** once all dispatch is API-driven) |
| TA flow: `approval=approved` → Worker dispatch                                                | TA flow: `approval=approved` → wait → **API dispatch** on explicit requester action                                 |

After the epic, **peer-approved TAs dispatch only when the requester calls the API** (from boundary via **`zoa action run --execution-id …`**, or equivalent). Worker remains for async Job polling and hygiene — not for “someone approved, surprise execution.”

Update **worker-routes.md** and metrics when this lands so operators are not told to expect reconciler dispatch.

### DynamoDB and Terraform (no approval-specific GSI)

Peer approval does **not** add a DynamoDB GSI on an `approval` attribute.

| Operation | Mechanism |
| --------- | --------- |
| Approve / reject | `GetItem` + `UpdateItem` on table PK (`executionId` / break-glass `requestId`) |
| Fleet / history with `--approval`, `--decided-by` | Existing **`date-bucket-index`** + `FilterExpression` (same pattern as target/status/action filters today) |
| Legacy **`dispatchApproved`** | Queried **`target-status-index`** with lifecycle **`status=approved`** — scaffolding for “reconciler auto-dispatch,” **not** a shipped peer-approval product feature. Removing auto-dispatch after approve does **not** require a new index; it **stops using** that reconciler path for peer TA. |

**Seaplane Terraform (this epic):** wire central **`ZOA_APPROVAL_*`** and S3 read IAM on **Access** and **API** Lambdas only (not Worker). **Executions table** schema may gain an **`approval`** attribute on items; **no table/GSI change** required for v1. **Gap (78406):** **Access** still needs **`EXECUTION_TABLE`** env + DynamoDB IAM if laptop **`zoa action approve`** should mutate TA rows (today break-glass paths dominate on Access; TA laptop approve is not fully wired). Align comments in **`terraform/modules/zoa/dynamodb.tf`** with **`zoa action list`/`history`** (root **`zoa runs`** is gone).

### TA requester UX (SRE-simple: id only on the second step)

**Problem:** Re-typing action name, target, params, and reason on execute is error-prone and unlike break-glass (`activate <id>` only).

**Flow:**

1. **First `zoa action run`** (action + params + `--reason`): if effective policy requires approval, API **creates** execution row (`approval=pending`, lifecycle **not** dispatched), returns **`approval_required`** with `execution_id` and an **`approval_hint`** (copy-paste CLI for an approver — laptop Access line is primary; boundary line optional).
2. Requester asks peers **out-of-band** (no notifier in v1); peers run pillar approve commands (`zoa action approve …` / `zoa breakglass approve …`).
3. **Second step — one identifier, no repeated action line:**

**Recommended (epic default):**

```bash
zoa action run --execution-id <uuid>
```

- CLI may omit action/params on the wire; server loads row, verifies `approval=approved`, params hash unchanged, same operator/session rules as create, then **dispatches** (sync in API or async Job — same as today’s dispatch path, but **only here**).
- Optional flags: `--wait` (poll to terminal), `-o json`. **Do not** require `--reason` again if stored on row (unless policy demands re-confirm — defer).

**Acceptable alias** (if `run` without action feels odd): `zoa executions start <uuid>` — same API, documented as synonym. Avoid a separate top-level verb per pillar.

**Boundary vs laptop:** same flag and id; boundary uses `ZOA_API_URL` scope. Hint text:

```text
After approval: zoa action run --execution-id <uuid>
```

**HTTP:** `POST /api/v0/executions/{id}/dispatch` (or pillar-nested path if metrics need action name — **id** is authoritative). Not triggered by Worker.

Break-glass analogue: `request` → approve → **`activate <id>`**; TA analogue: `action run` (create) → approve → **`action run --execution-id <id>`** (dispatch).

### Access Lambda (laptop approve/reject)

**HANDLER_MODE=access** today registers sessions, targets, deployments, and provisional `POST /api/v0/approve|reject/{id}`. Epic work:

- Extend **Access route registration** so laptop approve/reject is supported for **both** break-glass and TA executions (same per-mode allowlist pattern as existing Access handlers).
- May require **execution store** on Access or forwarding to the correct regional API for MC-scoped rows — design in implementation; **most approvers use laptop → Access**, not boundary.
- Pillar-explicit HTTP on Access (and API) replaces long-term reliance on break-glass-first UUID table probe.

## CLI and HTTP routing

ZOA CLI quality is a product differentiator. **Approval must feel like the rest of `zoa`** — same verbs, predictable copy/paste hints, minimal “laptop vs boundary” cognitive load.

### Problems with today’s provisional routing

- Shared `/approve/{uuid}` with **break-glass-first table probe** is fragile (pillar is implicit; do not rely on probe order).
- Laptop **compound id** is only `deployment/<uuid>` — routes Access but does **not** say TA vs break-glass.

### Scope: what can be approved from where?

| Context             | Deployment scope                                                                                                                                                                                                                                                                           | Target scope                                                                                                                                                                                                                                     |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **Laptop (Access)** | Any **deployment** visible for the environment you authenticated to via `rh-aws-saml-login` (often many regional/ephemeral deployments in one env). Compound id **must** include **`deployment/`** prefix so Access reaches the correct regional Access Lambda (SSM `/zoa/deployments/*`). | Approver may approve TA or break-glass for **any target cluster** in that deployment (RC or MC rows), not only the same target as the requester’s session.                                                                                       |
| **Boundary (API)**  | **Single deployment** — implied by boundary context (`ZOA_DEPLOYMENT_NAME` / `ZOA_API_URL`). Approver is someone who can Exec into **that** deployment’s VPC.                                                                                                                              | Same deployment: may approve **other targets** in that deployment (e.g. MC grant while sitting in RC boundary, or vice versa), subject to IAM and row `target_cluster` rules — **not** required to match the approver’s current boundary target. |
| **Out of scope**    | Laptop cannot approve deployment B while only holding credentials for env A. Boundary cannot approve another deployment’s requests without starting a session there.                                                                                                                       |                                                                                                                                                                                                                                                  |

### CLI UX goal: pillar commands, two spellings of the same ID

**Epic choice (Dec 2025):** use **`zoa action approve|reject`** and **`zoa breakglass approve|reject`** so the CLI family matches Access/API routing. Root `zoa approve` may remain briefly as compat only.

| Context  | Trusted Action                         | Break-glass                                        |
| -------- | -------------------------------------- | -------------------------------------------------- |
| Laptop   | `zoa action approve <deployment>/<id>` | `zoa breakglass approve <deployment>/<request-id>` |
| Boundary | `zoa action approve <execution-id>`    | `zoa breakglass approve <request-id>`              |

- Boundary commands talk to **API** (deployment already scoped).
- Laptop commands talk to **Access**; leading `deployment/` is the same **routing prefix** as `zoa session terminate <deployment>/<id>` — not part of grant identity.
- **Copy/paste hints** from the API should show **both** lines when useful (“on laptop use … / on boundary use …”) so operators are not forced to mentally translate.

Parser: extend `pkg/compoundid` (or `approvalid`) to accept 2-segment (boundary) and 3-segment (laptop) forms for approve/reject only. **Reject** legacy 2-segment `deployment/<uuid>` for approve once migrated.

Optional convenience (later): on laptop, if exactly one deployment is configured, allow defaulting deployment — **not** v1 if it harms explicit hints.

### HTTP: shared implementation, explicit routes

**Code:** one **`pkg/approval`** implementation for peer decision + policy check.

**HTTP (preference for observability):** a **single route family** with `{kind}` in the path so metrics and logs can use one dimension (`kind=breakglass|execution`) without table probing:

```http
POST /api/v0/approvals/{kind}/{id}/approve
POST /api/v0/approvals/{kind}/{id}/reject
```

Access Lambda forwards the same paths (after stripping / validating `deployment` from compound laptop ids). Alternative nested paths (`/breakglass/requests/{id}/approve`, `/executions/{id}/approve`) are acceptable if OpenAPI grouping wins, but EMF dashboards should still emit **normalized** `ApprovalDecision` metrics with `kind` — avoid “hidden” routing that differs per pillar.

**Do not** retain break-glass-first UUID probe as the long-term contract.

Deprecated during migration: shared `POST /api/v0/approve/{id}` only as a thin wrapper requiring `kind` query param or rejecting ambiguous ids.

### Inspection before approve

| Pillar      | Today / proposed                                         |
| ----------- | -------------------------------------------------------- |
| Break-glass | `zoa breakglass get <id>`                                |
| TA          | `zoa action get <execution-id>` (after pillar migration) |

No separate `zoa approval show` unless we later unify output — avoid a third command tree unless unified UX wins.

## Authorization policy (open)

Baseline evaluator rules (fail closed):

- Approver UID ∈ snapshot (when directory-backed policy applies).
- Respect **`min_count`**: accumulate distinct valid approvals until threshold met.
- **`not_requester`** (and environment **self-approval** overrides) per effective catalog + tier.
- Approver in management hierarchy under **any** UID in **`ZOA_APPROVAL_ROOT_APPROVER_UIDS`** (interim static directory only).
- **Country / jurisdiction:** when catalog enables it, match directory **`country`** on requester and/or approver; **v1 ships with this path untyped in catalog** (no FedRAMP/Canada enforcement until compliance defines the rule set).

**Engine:** Go vs embedded OPA/Rego remains open ([approval-workflow.md](approval-workflow.md)). Requirement: **policy behind an interface** either way; Rego can express `min_count`, multi-director trees, and country predicates when we adopt the gist fully.

Audit should record **which directory object** was used (bucket, key, optional `VersionId`; `LastModified` only if we enable freshness rules).

## CI and test identities

| Actor            | Identity                                 | Directory                                                                                                                                    |
| ---------------- | ---------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- |
| Human (SAML)     | UID on STS session name                  | In snapshot if they are approvers                                                                                                            |
| Prow / e2e robot | e.g. `seaplane-e2e` or dedicated CI role | **Not** in the employee directory — use catalog `none`, env overrides, or **two test principals** with distinct session names for peer tests |

Peer-approval e2e uses **two** principals when self-approval is off. In **ephemeral / lower tiers**, policy may allow **self-approval** so one CI principal can request and approve to prove laptop (Access) and boundary (API) paths without a second human.

### E2E expectations (functional suite)

- Happy path: `zoa action run` → `zoa action approve` → explicit dispatch; `zoa breakglass request` → `zoa breakglass approve` → `zoa breakglass activate`.
- **Dual surface:** at least one spec approves from **laptop via Access** (compound `deployment/id`); at least one from **boundary via API** pillar commands.
- Assert **`approval_hint`** on `approval_required` responses; assert approve alone does **not** dispatch TA.
- Negatives: dispatch before approve, invalid id; self-approve **rejected** when environment is production-class; self-approve **allowed** in ephemeral when configured.
- Regression: catalog `authorization.approval: none` smoke unchanged (`docs/e2e-testing.md` labels).

### Observability (regional)

- EMF/Prometheus on Access and API: approval outcomes by pillar, `policy_denied`, `directory_load_error` (names TBD).
- **rosa-seaplane** `alerting-rules` PrometheusRule CRs; promtool / e2e-monitoring where applicable.
- IC can correlate approval and directory failures in Thanos/Grafana.

## Delivery workstreams (ROSAENG-60292)

Suggested dependency order: **internal directory (4)** → parallel **pillar CLI (1)**, **seaplane infra (3)**, **core (2)** → **steady-state docs (5)** with 1+2+3+4 → **e2e (6)** and **observability (7)** with core.

### 1 — CLI pillar alignment (`rosa-hyperfleet-zoa`) — **done on `main`**

**Shipped (ROSAENG-78404 / merged):** Trusted Actions under **`zoa action …`**; **`zoa session …`** and **`zoa breakglass …`** as peer families; shared list/history contract; root **`zoa runs`** removed. Remaining epic work uses pillar verbs only (approve/reject, `action run --execution-id`). Short-lived compat wrappers may exist for API skew — not steady-state docs.

### 2 — Approval core (`rosa-hyperfleet-zoa`)

**`pkg/approval`:** directory provider, policy (fail closed), shared approve/reject, audit (`decided_by`, `decided_at`, directory metadata). Refactor from `breakglass_workflow` / `breakglass_approval`. Executions gain **`approval`** column; no dispatch on create when peers required; remove Worker **`dispatchApproved`** / approval-driven `route=execute`. **TA second step:** `zoa action run --execution-id` (frozen params). **CLI:** `zoa action approve|reject`, `zoa breakglass approve|reject`; laptop `deployment/id`. **Access + API** pillar routes; list filters `--approval`, `--decided-by` on action list/history. **No notifications;** **`approval_hint`** on `approval_required`. Session **`platform_environment`** at policy time. **Done when:** pillar routing is contract; peer TA/break-glass flows match product table above; tests cover policy, hints, self-approval by tier.

### 3 — Seaplane infrastructure (`rosa-seaplane`)

Pipeline: one central SSM read (`root_approver_uids`); Terraform sets `ZOA_APPROVAL_*` on **Access** and **API** (including MC API). IAM `s3:GetObject` on central `directory.json`. **Worker:** no directory env. **Access:** add execution-table env/IAM for laptop TA approve when implementing 78406. **DynamoDB:** no new GSI for approval (see [DynamoDB and Terraform](#dynamodb-and-terraform-no-approval-specific-gsi)). **Done when:** plan shows Lambda env populated and Access can read/update execution rows when required.

### 4 — Internal directory (`rosa-seaplane-internal`)

**Interim only:** central account-regional S3, hand-maintained `directory.json`, bucket policy (`*-zoa-lambda` RC+MC, `*-zoa-access-lambda` RC only), SSM `root_approver_uids` only. **Done when:** control-account apply creates bucket + object + SSM.

### 5 — Steady-state documentation (cross-repo)

Operator docs only in shipping repos: `approval-workflow.md`, cli-reference, api-reference, worker-routes, lambda-model, execution guides — **no** internal proposal in operator paths. Covers pillar approve/reject, two-step TA, no notifiers, hints, environment/self-approval. Closes when 1–4 ship.

### 6 — E2E

As [E2E expectations](#e2e-expectations-functional-suite).

### 7 — Observability

As [Observability](#observability-regional).

## Implementation phases (suggested)

1. **Terraform (internal):** central S3 (+ Git JSON); SSM `root_approver_uids`; cross-account bucket policy.
2. **Terraform (seaplane):** one SSM read → `ZOA_APPROVAL_ROOT_APPROVER_UIDS`; bucket env from Terraform; IAM central S3 read.
3. **Pillar CLI:** **done** on main (`zoa action` list/history; no root `zoa runs`).
4. **`pkg/approval` + HTTP/CLI:** pillar approve/reject on Access and API; deprecate UUID probe; `approval_hint`.
5. **TA schema + Worker:** `approval` column; remove `dispatchApproved`; `zoa action run --execution-id`.
6. **Catalog + env merge:** overrides and self-approval rules by tier; conformance tests.
7. **E2E + observability +** sync [approval-workflow.md](approval-workflow.md) for operators.

## Open decisions (track in epic)

| #   | Topic                                 | Options / notes                                                                                    |
| --- | ------------------------------------- | -------------------------------------------------------------------------------------------------- |
| 1   | Final JSON schema                     | `uid` + `manager` minimum                                                                          |
| 2   | Directory delivery                    | Git file in internal + S3 object (v1) vs upload-only                                               |
| 3   | SSM handoff (central)                 | `/infra/zoa/approval-directory/root_approver_uids` only; bucket coordinates in Terraform            |
| 4   | Cross-account S3 read                 | Bucket policy vs central assumable reader role                                                     |
| 5   | `ZOA_APPROVAL_ROOT_APPROVER_UIDS`     | Comma-separated; **internal** → central SSM only (interim)                                         |
| 6   | Snapshot freshness                    | Defer / optional (static file)                                                                     |
| 7   | Go vs OPA                             | Interface first                                                                                    |
| 8   | TA second-step command                | **Resolved:** **`zoa action run --execution-id <uuid>`** (optional alias e.g. `zoa executions start` TBD) |
| 9   | HTTP route shape                      | Prefer `/api/v0/approvals/{kind}/{id}/approve` for metrics                                         |
| 10  | Migration from 2-segment compound ids | Dual-parse period?                                                                                 |
| 11  | Approval CI on shared ephemeral       | Dedicated test action vs env-only overrides                                                        |
| 12  | Country in v1                         | Schema + evaluator ready; **no** catalog enforcement until compliance defines rules (e.g. US / CA) |
| 17  | `min_count` > 1                       | Core must count distinct approvers; may land after `min_count: 1` peer paths                       |
| 13  | `ZOA_PLATFORM_ENVIRONMENT`            | `eph-dev`, `eph-ci`, `int`, `stage`, `prot`                                                        |
| 14  | Per-env approval overrides            | seaplane `config/` merge in `pkg/approval`                                                         |
| 15  | Worker `dispatchApproved`             | Remove for peer TA; keep poll/GC/reaper                                                            |
| 16  | IC central operator login (74932)     | Deferred; PR #100 + Jira comment 19738639; not a 60292 dependency                                  |

## Summary

We can ship peer approval **before Identity Center** with a **temporary static directory** (manual Git in internal → central S3, **no automation**), **central SSM** feeding **seaplane** Lambda env, and a **swappable directory provider** (`static-s3` today, IdC later). The durable work is **`pkg/approval`** and pillar UX; the S3 bucket is **throwaway infrastructure** once IdC lands. **Cross-account S3 read** from RC/MC Lambdas is the interim infra loop. Full workstream list: [Delivery workstreams](#delivery-workstreams-rosaeng-60292).
