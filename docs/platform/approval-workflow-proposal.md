# ZOA approval workflow — implementation proposal

| Field            | Value                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Status**       | **Peer workflow v1 shipped** on `feat/approval-workflow` / landing to `main`: `pkg/approval`, pillar HTTP, CLI dispatch, Worker expire, Seaplane `ZOA_APPROVAL_*` + directory env on Access/API. **Operational truth:** [approval-workflow.md](approval-workflow.md). This file keeps **decisions + delivery history**; sections below may still read like a proposal where not yet refreshed. **Open:** observability, dedicated peer e2e, IdC directory provider. |
| **Last updated** | 2026-12-30                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| **Tracking**     | Jira epic **ROSAENG-60292** (paste from local drafts; not stored in this repo)                                                                                                                                                                                                                                                                                                                                                                                      |
| **Related**      | [Approval workflow (today)](approval-workflow.md) · [Gist (target authZ)](https://gist.github.com/jmelis/cf4d564ff34909f208557315fd71eed0) · [ROSAENG-74932](https://redhat.atlassian.net/browse/ROSAENG-74932) (IC operator access — deferred)                                                                                                                                                                                                                     |

This document records **product and engineering decisions** for peer approval. **Implemented behavior** and **tier × env × catalog** are in [approval-workflow.md](approval-workflow.md) (see [Policy by tier](approval-workflow.md#policy-by-tier-interim-s3-directory)). Code (`pkg/approval`, Seaplane Terraform) wins on conflict until this doc is updated.

## Goals

1. **One shared approval model** for Trusted Actions (TA) and break-glass — same vocabulary, shared library code, aligned Dynamo columns where rows represent approvable work.
2. **Peer approval** when catalog metadata requires it (`authorization.approval` ≠ `"none"`), with **identity from SigV4 / SAML** (operator UID), never from an untrusted client field.
3. **Explicit human steps** — approving a request must **not** auto-run the underlying operation (TA dispatch or break-glass activate). The requester chooses **when** to execute after approval — break-glass **`activate`**, TA **`zoa action run <execution-uuid>`** / `…/dispatch` on API (**shipped**).
4. **Usable laptop and boundary paths** — approvers on the laptop talk to **Access**; approvers inside a boundary talk to **API** for that deployment. Routing must be **obvious from the CLI**, not table probing by UUID.
5. **Interim org data without IAM Identity Center** — a **minimal, environment-scoped** employee snapshot for approver eligibility until IdC/Rover integration is available.

## Interim directory bootstrap (explicitly temporary)

This epic **does not** wait on IAM Identity Center. Until IdC is the org source of truth:

| Aspect             | v1 (now)                                                                                                                                           | Later (IdC)                                                              |
| ------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------ |
| **Purpose**        | Unblock **approval workflow E2E** and `pkg/approval` policy development                                                                            | Production workforce + hierarchy from IdC/IGA                            |
| **Directory**      | **Static** JSON — **current Seaplane operator team only**, edited by engineers in **rosa-seaplane-internal**                                       | Directory **provider** reads Identity Center (or mapped SCIM attributes) |
| **Automation**     | **None** — no LDAP export jobs, no CI directory sync, no auto-updates from HR                                                                      | IdC/IGA provisioning owns user lifecycle                                 |
| **Storage**        | Private **central** S3 (account-regional): `rosa-seaplane-zoa-approval-directory-<control_account_id>-us-east-1-an` / `directory.json`             | Provider implementation detail; S3 path likely retired                   |
| **Handoff**        | Central SSM `/infra/zoa/approval-directory/root_approver_uids` only → seaplane pipelines; bucket/key/region **derived by convention** in Terraform | Same **provider interface** in code; swap backend only                   |
| **SSM `provider`** | `static-s3`                                                                                                                                        | e.g. `identity_center`                                                   |

The **approval pillar** (CLI routing, Dynamo columns, policy engine, fail-closed checks) is the durable design. The **directory backend** (today: one S3 object) is deliberately the **easy piece to interchange** — keep a small `DirectoryProvider` (or equivalent) boundary in `pkg/approval` so static S3 and future IdC share approve/reject UX.

## Non-goals (initial epic)

- Web UI or separate approval product surface.
- **Approval notifications (v1)** — no Slack, email, or PagerDuty when something waits on peers. The requester asks a colleague out-of-band.
- Global Red Hat employee directory.
- IAM Identity Center as a hard dependency for **approval** (keep a pluggable **directory provider** interface; v1 uses interim static S3 directory).
- **IAM Identity Center for central ZOA operator login** ([ROSAENG-74932](https://redhat.atlassian.net/browse/ROSAENG-74932)) — design started in [this comment](https://redhat.atlassian.net/browse/ROSAENG-74932?focusedCommentId=19738639) and [rosa-enhancements PR #100](https://github.com/openshift-online/rosa-enhancements/pull/100); **not pursuing for now** because it needs **RH IT** (IBM IGA / SCIM), **FinOps / AWS payer account owners** (rh-control, osd-staging-1), org policies, and related security stakeholders — unrelated blocker to shipping peer approval on today’s SAML/`rh-aws-saml-login` path.
- Auto-executing TA or break-glass on approve (see [Execution after approval](#execution-after-approval)).

## Implementation norms

These apply to every story under **ROSAENG-60292**. They are intentional guardrails — not suggestions.

| Norm                         | Meaning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| ---------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Match the repos**          | **rosa-seaplane-zoa:** Cobra wiring in `internal/cli/`, HTTP in `pkg/api/`, persistence in `pkg/store/`, worker routes in `pkg/scheduler/` — same layout, naming, and test style (`make verify` / `make test`, conformance gates) as today. **rosa-seaplane:** extend existing `terraform/modules/zoa-*`, pipeline SSM threading, and `config/` → `render.py` patterns; run `make pre-push` before merge. **rosa-seaplane-internal:** Terragrunt units and module style already used for control-account ZOA directory. Read the nearest neighbor before adding code (break-glass approve/reject, action list/history, Access handler registration). |
| **Stick to the plan**        | Implement what this proposal and the epic workstreams describe — pillar approve/reject, `pkg/approval`, directory provider, explicit TA dispatch, seaplane env/IAM. Do **not** open parallel designs (new services, notification sidecars, approval UI, extra DynamoDB indexes, “while we’re here” refactors). Unlisted ideas belong in Jira follow-ups, not in the epic PR.                                                                                                                                                                                                                                                                         |
| **No reinventing the wheel** | Prefer **refactor and share** existing break-glass approval paths over new generic frameworks. Reuse list/filter helpers (`listscope`, `list_query`, existing GSIs). Reuse IAM/env patterns from other ZOA Lambdas. If IdC, OPA, or LDAP sync is not in [Non-goals](#non-goals-initial-epic) / [Open decisions](#open-decisions-track-in-epic) as in-scope for v1, **do not** build it “for flexibility.”                                                                                                                                                                                                                                            |
| **No over-engineering**      | Smallest correct diff: one provider interface for directory swap is enough — no plugin registries, no caches, no background sync jobs in v1. Avoid new abstractions that only serve one call site. Defer knobs, feature flags, and “future-proof” APIs unless the epic explicitly needs them. When two implementations fit, pick the one already in the tree.                                                                                                                                                                                                                                                                                        |

**Review bar:** Would this PR look like it was written by the same team that shipped break-glass approval and the action pillar? If not, simplify.

## Product decisions (2025-12-18)

| Topic                              | Decision                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| ---------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Approver UX**                    | When create/run returns **approval required**, the API includes a **copy-paste hint** — a ready-made CLI line. **Primary path:** laptop → **Access** (`zoa action approve <deployment>/<execution-id>` / `zoa breakglass approve <deployment>/<request-id>`). Boundary → **API** with pillar commands is also supported.                                                                                                                                                               |
| **CLI pillars**                    | Approve/reject live under **`zoa action …`** and **`zoa breakglass …`** (not root `zoa approve` with a type flag) so Access/API know store and pillar without UUID table probes. **TA pillar shipped on main** (ROSAENG-78404): root **`zoa runs`** is removed — fleet/history use **`zoa action list`** / **`zoa action history`**.                                                                                                                                                   |
| **Access Lambda**                  | Today Access owns sessions, targets, and deployments. Extend the **Access route surface** for approve/reject on **both** break-glass and TA (same per-mode allowlisting as existing Access handlers). Most approvers use laptop/Access.                                                                                                                                                                                                                                                |
| **ZOA environment**                | Short tier id on **Access + API** Lambdas (`ZOA_ENVIRONMENT`) and in central **deployment SSM** for CLI (`zoa deployments` / `targets`). Policy merge uses **Lambda env**, not session overrides. See [ZOA environment](#zoa-environment).                                                                                                                                                                                                                                             |
| **Single peer review**             | **One** human **approve** or **reject** per row (no quorum, no second signature). Persist **`reviewer`** + **`reviewed_at`** + **`approval`**. Empty approve/reject body. **No Dynamo migration** — greenfield fields only.                                                                                                                                                                                                                                                            |
| **POC break-glass approval**       | Pre-epic break-glass peer code is **non-functional placeholder** — **100% replaced** by this design; **no** backward compatibility. **No Lambda auto-approve on create** (delete `ApproveBreakglassOnCreateWhenNoPeerWorkflow` / synthetic `"auto"` approver).                                                                                                                                                                                                                         |
| **When approval workflow applies** | **Only** when the pillar catalog defines **`authorization.approval`** as a **peer object** with **`checks`** (not the scalar **`none`**). Then row starts **`approval=pending`** until **`POST …/approve`** or **`reject`**. **`authorization.approval: none`** → **fast path**: no approve HTTP; **`approval=none`** on the row. **Tier `ZOA_APPROVAL_ENFORCE_*` flags never turn workflow on** — they only gate _which reviewer checks run_ when the catalog already required peers. |
| **Self-review**                    | **`reviewer == operator`** on approve/reject. **Go** gate: **`ZOA_APPROVAL_ALLOW_SELF_APPROVAL`** (humans) **or** **`ZOA_APPROVAL_E2E_OPERATOR_UIDS`** (`seaplane-e2e`). **One Rego** — see [Authorization policy](#authorization-policy).                                                                                                                                                                                                                                             |
| **Catalog `approval: none`**       | **No approval workflow** — not “elevated bar absent but still approve HTTP.” Row column **`approval=none`** (not empty, not synthetic `approved`). **Trusted Actions** may use `none` for most actions.                                                                                                                                                                                                                                                                                |
| **Break-glass catalog**            | **Every shipped profile** uses a **peer object** in `authorization.approval` (not `none`). Ephemeral tiers use **`allow_self_approval`** so the requester can call approve; production-class tiers require a different peer.                                                                                                                                                                                                                                                           |
| **Row `approval` values**          | `none` \| `pending` \| `approved` \| `rejected`. Only `approved`/`rejected` set **`reviewer`** / **`reviewed_at`**.                                                                                                                                                                                                                                                                                                                                                                    |
| **Audit**                          | **`reviewer`**, **`reviewed_at`**; directory provenance in audit log / metrics (bucket, key) — not a policy snapshot on the row.                                                                                                                                                                                                                                                                                                                                                       |

## Current baseline (code)

| Area                | Today                                                                                                                                                                                           |
| ------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Catalog             | Shipped **break-glass** profiles and **`reboot_rds_instance`** use peer **`checks`** (`directory`, `title`, `title_level`, `root_chain`, `country`); most other TAs use **`approval: "none"`**. |
| Break-glass rows    | Split **`status`** (lifecycle) and **`approval`** (peer outcome). Pre-epic paths (**auto-approve on create**, `"auto"` approver) are **deleted**, not migrated.                                 |
| Break-glass UX      | **Four human steps:** `request` → **`approve`** (laptop or boundary; may be self on ephemeral) → **`activate`** (boundary only; credentials).                                                   |
| TA rows             | **`status`** lifecycle + **`approval`** column; peer path: approve does **not** dispatch — operator **`zoa action run <uuid>`** on API only.                                                    |
| HTTP approve/reject | Pillar routes on Access + API (`breakglass/requests/…`, `trusted-actions/runs/…`); legacy shared `/approve/{id}` removed.                                                                       |
| Laptop CLI          | `zoa approve <deployment>/<request-id>` / `zoa reject …` → Access (compound id for deployment routing only).                                                                                    |
| Identity            | Operator from authenticated principal ([identity bridge](identity-bridge.md) on API; Access uses STS session name / ARN tail).                                                                  |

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

### Directory entry shape (LDAP today, IdC/IGA tomorrow)

**Do not** pre-normalize job families in the snapshot. Interim **`directory.json`** (and the future Identity Center provider) keep **HR/LDAP-shaped fields** so we do not depend on a custom enrichment pipeline that IdC will not reproduce.

| Field            | v1 (see `rosa-seaplane-internal/.../directory.json`)                        | IdC / SCIM 2.0 analogue (AWS)                                                                                                                                                                                                                           |
| ---------------- | --------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `uid`            | yes — ZOA `operator`                                                        | `userName` (mapped from IdP; today SAML session name tail)                                                                                                                                                                                              |
| `manager`        | yes — DN string e.g. `uid=org-root-approver,cn=users,...`                   | `enterprise.manager.value` / `$ref` ([SCIM user attrs](https://docs.aws.amazon.com/singlesignon/latest/developerguide/limitations.html), [attribute mappings](https://docs.aws.amazon.com/singlesignon/latest/userguide/attributemappingsconcept.html)) |
| `title`          | yes — free text e.g. `Principal Software Engineer`, `Director, Engineering` | SCIM `title`                                                                                                                                                                                                                                            |
| `c`              | yes — country on LDAP entry                                                 | Often via `locale` / org attrs; map into `country` in provider when IdC lands                                                                                                                                                                           |
| `dn`, `memberOf` | optional audit / managers-list                                              | Not required for v1 policy; keep if LDAP export includes them                                                                                                                                                                                           |

**References (examples, not Red Hat-specific payloads):**

- [IAM Identity Center SCIM — supported user attributes](https://docs.aws.amazon.com/singlesignon/latest/developerguide/limitations.html) (`title`, enterprise `manager.value`, department, …).
- [Attribute mappings concept](https://docs.aws.amazon.com/singlesignon/latest/userguide/attributemappingsconcept.html) (`${path:title}`, `${path:enterprise.manager.value}`, …).
- [AWS sample AD → SCIM sync](https://github.com/aws-samples/aws-iam-identity-center-scim-sync/blob/main/UserAndGroupSCIM-Sync.ps1) (shows `title` on the SCIM user object).

**Policy implication:** At approve time Rego evaluates **`peer.required_title`** (IC keywords resolved from catalog **`title` + `title_level`** and Lambda **`ZOA_APPROVAL_TITLE_MIN_LEVEL_*`**) on the **reviewer** entry only — not the operator/requester. **People managers** are recognized in Rego (see [Title and manager rules](#title-and-manager-rules)). **`manager`** DN fields build the chain toward **`ZOA_APPROVAL_ROOT_APPROVER_UIDS`** when **`checks.root_chain`** and **`ZOA_APPROVAL_ENFORCE_REVIEWER_ROOT_CHAIN`** apply.

No email in the object. Directory scope: **current ROSA / Seaplane operators** (hand-maintained v1; IdC provider later).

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

| Repo                       | Owns                                                                                                                                                                                                                                                                                                |
| -------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **rosa-seaplane-internal** | Central-account **S3 bucket** (account-regional namespace, private), **hand-maintained** `directory.json`, bucket policy (`*-zoa-lambda` RC+MC; `*-zoa-access-lambda` RC only; plus PrincipalAccount + PrincipalOrgPaths), **central SSM** `/infra/zoa/approval-directory/root_approver_uids` only. |
| **rosa-seaplane**          | RC/MC **runtime only**: pipelines read **root UIDs** from central SSM; bucket coordinates computed in `zoa-lambda` / `zoa-access` (same name formula as internal). Lambda **env vars** `ZOA_APPROVAL_*`. No directory JSON or UID lists in the public repo.                                         |

**SSM as the handoff (central account, orchestration pipelines):**

Internal does **not** publish directory JSON or root-approver UIDs in the public seaplane repo. Instead:

1. **Internal** `control-account` (per environment) creates the **account-regional** bucket and object, and writes SSM **`root_approver_uids`** only (from `env.hcl`).

2. **RC/MC CodeBuild** (central creds) calls `get_central_ssm_parameter "/infra/zoa/approval-directory/root_approver_uids"`; bucket/key/region are fixed in `zoa-lambda` / `zoa-access` Terraform (`rosa-seaplane-zoa-approval-directory-<central_account_id>-us-east-1-an`, `directory.json`).

3. ZOA Lambdas call **S3 GetObject** on the central bucket at approval time. The JSON body is **not** in SSM.

**Deployment and target registry (central account):** extend each record published to central-account SSM (`/zoa/deployments/<name>`, `/zoa/targets/<deployment>/…`) with an **`environment`** field (tier vocabulary below). **Access** and **API** resolve **`ZOA_ENVIRONMENT`** the same way they already resolve deployment identity — not a separate hand-tuned Lambda-only name. **`session_start`** copies **`environment`** onto the **session** row (and boundary task env) for policy context. Policy merge uses that tier plus catalog `authorization.approval` — e.g. **allow self-approval** in `eph-dev` / `eph-ci` — without weakening `prot`.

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

| Variable                                   | Purpose                                                                                                                                                                                                                                                                                                                                                                                                               |
| ------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `ZOA_APPROVAL_DIRECTORY_BUCKET`            | Central snapshot bucket name. **Not** in SSM or `config/` — Terraform derives it at apply when `zoa_approval_directory_central_account_id` + `zoa_approval_root_approver_uids` are both set (MC: pipeline `CENTRAL_ACCOUNT_ID`; RC: central account id). Formula matches internal: `rosa-seaplane-zoa-approval-directory-<central_account_id>-us-east-1-an` (`approval-directory.tf`). JSON payload stays in S3 only. |
| `ZOA_APPROVAL_DIRECTORY_KEY`               | Object key — constant `directory.json` (Terraform local, same as internal).                                                                                                                                                                                                                                                                                                                                           |
| `ZOA_APPROVAL_ROOT_APPROVER_UIDS`          | Comma-separated root UIDs. **Central SSM** `/infra/zoa/approval-directory/root_approver_uids` → RC/MC provision → `TF_VAR_*` → Lambda (see [SSM handoff](#infrastructure-ownership-internal-vs-rosa-seaplane)).                                                                                                                                                                                                       |
| `ZOA_APPROVAL_ALLOW_SELF_APPROVAL`         | Humans may **`reviewer == operator`** (Go gate before Rego). Pipeline: `zoa_approval_allow_self_approval` in `config/*/defaults.yaml`.                                                                                                                                                                                                                                                                                |
| `ZOA_APPROVAL_E2E_OPERATOR_UIDS`           | CI UIDs (`seaplane-e2e`); self-approve when `ALLOW_SELF=false`; sets all **`skip_*`** on self (Go fast path). Pipeline: `zoa_approval_e2e_operator_uids`.                                                                                                                                                                                                                                                             |
| `ZOA_APPROVAL_ENFORCE_REVIEWER_DIRECTORY`  | Tier gate × catalog `checks.directory` — reviewer must appear in snapshot. From `config/` → pipeline JSON (`zoa_approval_enforce_reviewer_*`).                                                                                                                                                                                                                                                                        |
| `ZOA_APPROVAL_ENFORCE_REVIEWER_ROOT_CHAIN` | Tier gate × catalog `checks.root_chain` — reviewer manager chain reaches root UIDs.                                                                                                                                                                                                                                                                                                                                   |
| `ZOA_APPROVAL_ENFORCE_REVIEWER_TITLE`      | Tier gate × catalog `checks.title` — reviewer title vs `peer.required_title`.                                                                                                                                                                                                                                                                                                                                         |
| `ZOA_APPROVAL_ENFORCE_REVIEWER_COUNTRY`    | Tier gate × catalog `checks.country` — reviewer country vs `ZOA_APPROVAL_REQUIRED_COUNTRY` when set.                                                                                                                                                                                                                                                                                                                  |
| `ZOA_APPROVAL_TITLE_MIN_LEVEL_DEFAULT`     | IC **band** floor when catalog `checks.title` ∧ `ZOA_APPROVAL_ENFORCE_REVIEWER_TITLE` and `checks.title_level: default`. Pipeline: `zoa_approval_title_min_level_default` (e.g. ephemeral `associate`, int/stage `principal`).                                                                                                                                                                                        |
| `ZOA_APPROVAL_TITLE_MIN_LEVEL_STRICT`      | Same gates; used when `checks.title_level: strict`. Pipeline: `zoa_approval_title_min_level_strict`.                                                                                                                                                                                                                                                                                                                  |
| `ZOA_APPROVAL_REQUIRED_COUNTRY`            | Required reviewer country when country check active (read in ZOA; wire in Seaplane when needed).                                                                                                                                                                                                                                                                                                                      |
| `ZOA_ENVIRONMENT`                          | Short tier (`eph-dev`, `eph-ci`, `int`, `stage`) — label on Lambdas/SSM from `zoa_environment.tf`; enforce flags are separate config keys.                                                                                                                                                                                                                                                                            |

Directory JSON and root approver UIDs stay in **rosa-seaplane-internal** (S3 + SSM). Public **rosa-seaplane** only threads coordinates into Lambda env. **No automated directory updates** in v1.

**Freshness:** optional `LastModified` gates later; not required for a rarely edited static Seaplane-team file.

## Shared approval package (**shipped: `pkg/approval/`**)

**`pkg/approval/`** is the shared library for both pillars (no longer TBD):

| Piece                                  | Location                                                      |
| -------------------------------------- | ------------------------------------------------------------- |
| Catalog `checks` + `ResolvePeerPolicy` | `catalog.go`, `catalog_auth.go`                               |
| Lambda settings → peer spec            | `settings.go`, `policy.go`                                    |
| S3 `directory.json` load               | `directory.go`                                                |
| Manager chain → root UIDs              | `manager_chain.go`                                            |
| Embedded Rego + eval                   | `rego/policy.rego`, `rego_eval.go`, `decision.go`             |
| Approve/reject on rows                 | `Engine` in `decision.go`; called from `pkg/api/*_service.go` |

HTTP adapters stay per pillar (`breakglass_approval.go`, `execution_approval.go`, `access_breakglass.go`). **Activate** (BG) and **dispatch** (TA) remain in those handlers after `approval=approved`.

### Environment-specific approval

| Layer           | Source                                                                                                                                                    | Example                                                             |
| --------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------- |
| **Action risk** | TA / break-glass catalog (`pkg/approval`)                                                                                                                 | `authorization.approval: none` **or** peer object with **`checks`** |
| **Tier gates**  | Seaplane → **`ZOA_APPROVAL_*`** — [Authorization policy](#authorization-policy) · [tier matrix](approval-workflow.md#policy-by-tier-interim-s3-directory) |

**Effective policy at approve time** = catalog for the row’s action/profile (API resolves from code) **+** tier overrides from **`ZOA_ENVIRONMENT`** on the **Lambda**. **Session does not override tier.**

Risk varies **per TA/BG** (catalog). Self-approval and root-chain vary **per deployed RC** (seaplane), not per catalog entry.

### ZOA environment

**Lambda env:** **`ZOA_ENVIRONMENT`** on **Access** and **API** only.

**Short tier id** (examples): `eph-ci`, `eph-dev`, `int`, `stage`, `prod`.

**Implemented in rosa-seaplane (approval epic):** **`environment_short`** in `config/<env>/defaults.yaml` — same inheritance path as **`deployment_name`** → pipeline `terraform.json` → Terraform → Lambda **`ZOA_ENVIRONMENT`** and SSM deployments **`environment`**.

| Concept                 | Where                                  | Ephemeral nuance                                                                                                                                                 |
| ----------------------- | -------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **`{{ environment }}`** | Render context                         | Config folder name: `ephemeral`, `integration`, `stage`, … — **not** `eph-ci` / `eph-dev`.                                                                       |
| **`deployment_name`**   | `config/defaults.yaml` + env overrides | Per instance: `us-east-1-<eph_prefix>`; Lambdas / discovery SSM.                                                                                                 |
| **`environment_short`** | `config/<env>/defaults.yaml`           | `int`, `stage`, `eph-dev`, `eph-ci` (ephemeral sets per pool in `config/ephemeral/defaults.yaml` + mc-only). **Not** the pipeline platform `environment` string. |

**rosa-seaplane-internal** splits pools (`eph-dev` / `eph-ci` `env.hcl`); public seaplane uses one `config/ephemeral/` with distinct **`environment_short`** values per pool.

| Layer                         | Deployment identity                 | Short tier (`environment_short`) |
| ----------------------------- | ----------------------------------- | -------------------------------- |
| **config/**                   | `deployment_name`                   | `environment_short`              |
| **pipeline `terraform.json`** | `deployment_name`                   | `environment_short`              |
| **Lambda env**                | `ZOA_DEPLOYMENT_NAME` (where wired) | **`ZOA_ENVIRONMENT`**            |
| **Central SSM JSON**          | `deployment_name`                   | **`environment`**                |

**E2E:** ephemeral `record_ready_environment` threads **`ZOA_ENVIRONMENT`** (arg 8) like **`deployment_name`**.

**CLI:** first column **ENVIRONMENT** on **`zoa deployments`** and **`zoa targets`**.

**Dynamo (sessions, break-glass, executions):** **no** `environment` column — same as today we do not surface deployment/region on those tables, only **target**.

### Authorization layout (peer + clocks — TA and break-glass)

**Split `authorization` into two siblings** (same section in catalog, different jobs):

1. **`approval`** — _who_ must peer-approve (shared shape).
2. **Hour fields** — _how long_ each approval-related phase may last (**not** inside the `approval` object).

`timeout_seconds` on TA is **execution** budget (sync/async run, Job/Lambda, mass gather, …) — **unrelated** to peer clocks.

#### Catalog `authorization.approval` (exactly one shape)

| Value                        | Workflow? | Row `approval` at create |
| ---------------------------- | --------- | ------------------------ |
| **`none`** (scalar)          | **No**    | **`none`**               |
| **Object** with **`checks`** | **Yes**   | **`pending`**            |

Wire shape (JSON):

```json
"approval": {
  "checks": {
    "directory": true,
    "title": true,
    "title_level": "default",
    "root_chain": true,
    "country": false
  }
}
```

| `checks` field    | Meaning                                                                                                                                                                                                                                                                                                                                     |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **`directory`**   | When true (and tier `ENFORCE_REVIEWER_DIRECTORY`), reviewer must exist in snapshot.                                                                                                                                                                                                                                                         |
| **`title`**       | When true (and tier `ENFORCE_REVIEWER_TITLE`), reviewer title rules apply.                                                                                                                                                                                                                                                                  |
| **`title_level`** | **`default`** or **`strict`** — when **`checks.title`** is true **and** tier **`ZOA_APPROVAL_ENFORCE_REVIEWER_TITLE`** is true, `ResolvePeerPolicy` picks `ZOA_APPROVAL_TITLE_MIN_LEVEL_DEFAULT` or `ZOA_APPROVAL_TITLE_MIN_LEVEL_STRICT` for `peer.required_title` at approve time. If either gate is false, the floor env is not applied. |
| **`root_chain`**  | When true (and tier `ENFORCE_REVIEWER_ROOT_CHAIN`), reviewer must reach `ROOT_APPROVER_UIDS`.                                                                                                                                                                                                                                               |
| **`country`**     | When true (and tier + `REQUIRED_COUNTRY`), reviewer country must match.                                                                                                                                                                                                                                                                     |

**Legacy parse:** top-level **`required_title`** (no `checks`) maps to `title: true`, `title_level: default`, `root_chain: true`, `directory: true`. **Legacy JSON** `"title": "strict"` inside `checks` unmarshals to `title: true`, `title_level: strict`.

Authoring in Go: **`approval.PeerBGAuth`** / **`approval.PeerTAAuth`** with explicit **`Checks`** fields — see [Policy by tier](approval-workflow.md#policy-by-tier-interim-s3-directory).

**Not in catalog (v1):** `min_approvers`, multi-approver counts, `peer_decisions[]`, or approve/reject body fields — one **`reviewer`** per row only.

Single approve **or** reject; store **`reviewer`** / **`reviewed_at`**.

#### Clocks: three naming layers (SRE bar)

ZOA is **not production** — rename freely. Use **different words per layer** so policy authors, operators, and code each see the right abstraction.

| Layer                                  | Audience                      | Break-glass                                      | Trusted Action                                      | Shared                                                                                                                                                                                                                                                    |
| -------------------------------------- | ----------------------------- | ------------------------------------------------ | --------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Catalog** (`authorization` siblings) | Profile/action authors in Go  | **`request_hours`**, **`grant_hours`**           | **`request_hours`**, **`dispatch_hours`**           | No **`default_`** prefix (nothing overrides these in v1). **Hours**, not `ttl`.                                                                                                                                                                           |
| **Row / API / CLI**                    | On-call, `jq`, `get` / `list` | **`request_expires_at`**, **`grant_expires_at`** | **`request_expires_at`**, **`dispatch_expires_at`** | Absolute **RFC3339**; CLI **`REQ_EXP`**, **`GRANT_EXP`**, **`DISPATCH_EXP`**.                                                                                                                                                                             |
| **`pkg/approval` (internal)**          | Implementers only             | Same hour names in code comments/docs            | Same                                                | Shared helpers, e.g. set **`request_expires_at`** from **`request_hours`** at create; set **`grant_expires_at`** / **`dispatch_expires_at`** from **`grant_hours`** / **`dispatch_hours`** at approve. **No `*_ttl` identifiers** in Go or operator docs. |

**Why not `grant_expires_at` on TA?** Break-glass is a _grant_; TA is _dispatch by_. Same machinery, pillar-specific row fields.

**Why `*_expires_at` on rows?** Each row stores **when** the window ends (absolute time). Catalog stores **how long** the policy allows (hours). Hours are **not** copied onto Dynamo rows (no policy snapshot on the item).

#### Who sees `request_hours` / `grant_hours` / `dispatch_hours`?

| Audience                                                        | Sees hours?                                                           | Sees `*_expires_at`?                                       |
| --------------------------------------------------------------- | --------------------------------------------------------------------- | ---------------------------------------------------------- |
| **Profile/action author** (Go catalog)                          | **Yes** — defines `authorization.request_hours`, etc.                 | No                                                         |
| **Operator** (`zoa breakglass describe`, `zoa action describe`) | **Yes** — static policy for that profile/action                       | On **`get` / `list`** for a concrete request/execution     |
| **Dynamo row**                                                  | **No**                                                                | **Yes** — `request_expires_at` + grant or dispatch expires |
| **`pkg/approval`**                                              | Reads hours from catalog when creating/approving; writes expires only | Implements GC against expires fields                       |

#### Two phases (shared logic — same vocabulary everywhere)

| Phase                               | While               | Catalog (hours)                                | Row (instant)                                      | GC when `status=pending`    |
| ----------------------------------- | ------------------- | ---------------------------------------------- | -------------------------------------------------- | --------------------------- |
| Waiting for peer decision           | `approval=pending`  | **`request_hours`**                            | **`request_expires_at`**                           | past request expires        |
| Approved, not yet activate/dispatch | `approval=approved` | BG **`grant_hours`** / TA **`dispatch_hours`** | **`grant_expires_at`** / **`dispatch_expires_at`** | past grant/dispatch expires |

At approve: post-approve expires = **`now + grant_hours`** or **`now + dispatch_hours`** (full hours from approve, not clipped to leftover request time).

#### Glossary (`authorization` hour fields)

Document in steady-state [approval-workflow.md](approval-workflow.md) (and in describe output help text):

| Field                | Pillars | Meaning                                                                                                                                                                                          |
| -------------------- | ------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **`request_hours`**  | BG + TA | Max time a row may stay **`approval=pending`** before peers must approve or reject. After this, **`status=expired`** (decision may still be `pending`).                                          |
| **`grant_hours`**    | BG only | After approve, max time to **`activate`** / **re-activate** the **same** request id (many times until `grant_expires_at`). Row: **`grant_expires_at`**. Credential TTL per activate is separate. |
| **`dispatch_hours`** | TA only | After approve, max time to **`run <execution-uuid>` once** (single dispatch per id). Row: **`dispatch_expires_at`**. Run duration = `timeout_seconds` after dispatch.                            |

**TA run:** `timeout_seconds` after dispatch only. **BG:** credential clock per activate ([execution.md](../break-glass/execution.md)). Jaime gist **`approval.ttl`** maps to **`grant_hours`** / **`dispatch_hours`**, not `request_hours`.

Rename break-glass catalog **`default_*` → `request_hours` / `grant_hours`**; add TA **`request_hours` / `dispatch_hours`**. **No policy JSON on Dynamo rows.**

### Operator UX (Google SRE bar)

| Principle                          | Break-glass                                         | Trusted Action                                 |
| ---------------------------------- | --------------------------------------------------- | ---------------------------------------------- |
| **One id, second step is id-only** | `activate <request-id>`                             | `run <execution-uuid>`                         |
| **Hints name the next command**    | approve → activate                                  | approve → `run <uuid>`                         |
| **Two deadlines**                  | `REQ_EXP` then `GRANT_EXP`                          | `REQ_EXP` then **`DISPATCH_EXP`**              |
| **`--wait`**                       | See [**CLI `--wait`**](#cli-wait-behavior-explicit) | Three TA cases (approval / execution / direct) |
| **Approve never executes**         | no activate on approve                              | no dispatch on approve                         |

Example catalog values (conformance caps elevated grants):

| Field                            | BG read | BG elevated | TA  |
| -------------------------------- | ------- | ----------- | --- |
| `request_hours`                  | 24      | 8–24        | 24  |
| `grant_hours` / `dispatch_hours` | 4       | 1–2         | 4   |

### Tier gates (Seaplane → Lambda env for this deployment)

| Source                                       | Variables                                                                                                                                           |
| -------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- |
| **`config/*/defaults.yaml` → pipeline JSON** | `zoa_approval_allow_self_approval`, `zoa_approval_e2e_operator_uids`, `zoa_approval_title_min_level_default`, `zoa_approval_title_min_level_strict` |
| **`config/` → pipeline JSON**                | `zoa_approval_enforce_reviewer_directory`, `…_root_chain`, `…_title`, `…_country` (all four `ENFORCE_REVIEWER_*` on Access + API Lambdas)           |
| **Central SSM → pipeline**                   | `zoa_approval_root_approver_uids` → `ZOA_APPROVAL_ROOT_APPROVER_UIDS`                                                                               |

```text
config/defaults.yaml + config/<env>/defaults.yaml
  → uv run scripts/render.py → deploy/.../pipeline-*-inputs/terraform.json
  → Terraform RC/MC apply → ZOA_APPROVAL_* on zoa-lambda + zoa-access
config/*/defaults.yaml + render → pipeline JSON → TF_VAR_* → ZOA_APPROVAL_* on Lambdas (ZOA_ENVIRONMENT still from zoa_environment.tf)
```

Full **checks × env** matrix: [approval-workflow.md#policy-by-tier-interim-s3-directory](approval-workflow.md#policy-by-tier-interim-s3-directory).

**Country:** catalog `checks.country: true` requires tier `ENFORCE_REVIEWER_COUNTRY` and non-empty `ZOA_APPROVAL_REQUIRED_COUNTRY` when enabled. Snapshot field **`c`** is the reviewer country code.

### CLI `--wait` behavior (explicit)

**POC bug (break-glass):** `isTerminalBreakglassStatus` treats lifecycle **`active`** as wait-complete because approve (and auto-approve) set **`status=active`** when **`approval=approved`** — not because **`activate`** ran. Refactor: break-glass **`--wait`** ends when **`approval`** is no longer `pending` (review complete), not on **`status=active`**.

#### Break-glass — `request --wait` / `get --wait`

| Poll until                                                                          | Success (exit 0)                                      | Does **not** do |
| ----------------------------------------------------------------------------------- | ----------------------------------------------------- | --------------- |
| `approval` → `approved` or `rejected`, or `status=expired` while `approval=pending` | `approval=approved` (**`status` may stay `pending`**) | **`activate`**  |

After success, stdout/metadata shows **`NEXT: zoa breakglass activate <id>`** (and peer approve hints while still `approval=pending`).

Replace `isTerminalBreakglassStatus` logic: terminal for **approval wait** = `(approval != pending) || (status == expired && approval == pending)` — **not** `active`.

#### Trusted Actions — `--wait` on `zoa action run` (three cases)

| Case                           | When                                                                                                 | Command                           | `--wait` waits for                                                         | Output when done                                                                      |
| ------------------------------ | ---------------------------------------------------------------------------------------------------- | --------------------------------- | -------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- |
| **1 — Approval required**      | API returns **`approval_required`** (row created, not dispatched)                                    | `run <action>` [`--wait`]         | **`approval`** → `approved` \| `rejected`, or request window **`expired`** | Metadata + hint `run <uuid>` — **no** TA output/logs                                  |
| **2 — Dispatch after approve** | Row has `approval=approved`, `status=pending`                                                        | `run <execution-uuid>` [`--wait`] | **Run lifecycle** → `succeeded` \| `failed` \| `timed_out` (poll if async) | Same as today: **output** on success, **logs** on stderr if failed (`printRunResult`) |
| **3 — No approval gate**       | API accepts create **and** dispatches in one step (no `approval_required`; today’s shipped behavior) | `run <action>` [`--wait`]         | **Case 2** — end of run only                                               | Output/logs as today                                                                  |

**CLI rule:** after `run <action>`, branch on response shape:

- `approval_required` → if `--wait`, poll **`get`** until review completes (`approval` ≠ `pending`) (case 1).
- Otherwise → existing execution wait (sync inline or async `poll` + `printRunResult`) (case 2 or 3).

**`zoa action get <id> --wait`:** if `status` still pre-dispatch (`pending` + `approval` not terminal), poll **approval** only (like case 1). Once `status=dispatched` or terminal run state, poll **execution** (today’s `get --wait`).

#### TA direct path (case 3)

When policy does **not** stop at peer approval (create → dispatch immediately), **`--wait` behavior is unchanged from main today**: wait for the TA to finish, then fetch output or logs on failure. No separate approve step in the operator flow.

### POST activate / dispatch — gates and 4xx

**`POST …/breakglass/requests/{id}/activate`** and **`POST …/trusted-actions/runs/{id}/dispatch`** require **`approval=approved`**. Otherwise **fail closed** with explicit codes (align break-glass activate vocabulary where possible):

| Condition                                                                       | HTTP    | Code (stable)                                  | Message intent                                   |
| ------------------------------------------------------------------------------- | ------- | ---------------------------------------------- | ------------------------------------------------ |
| `approval=pending`                                                              | **409** | `not_approved` / `approval_pending`            | Peer decision still required — run approve first |
| `approval=rejected`                                                             | **409** | `approval_rejected`                            | Request was denied — do not activate/dispatch    |
| `status=expired` (any window)                                                   | **410** | `expired`                                      | Request or grant/dispatch window ended           |
| `approval=approved` but past **`grant_expires_at`** / **`dispatch_expires_at`** | **410** | `grant_expired` (BG) / `dispatch_expired` (TA) | Approved too late — create a new row             |
| `approval=approved` but other lifecycle block (e.g. already dispatched)         | **409** | see below                                      | One-shot dispatch vs re-activate                 |

Also enforce existing rules: **operator** match, **target** match (break-glass), not terminal, etc.

Approve/reject endpoints: if `approval` already `approved` or `rejected` → **409** `already_reviewed`.

### Post-approve: many activates vs one dispatch (resolved)

| Pillar             | Operation                          | How many times?                                                                                                                                                              | Window                                                |
| ------------------ | ---------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------- |
| **Break-glass**    | **`activate`** same `request-id`   | **Many** — first activate sets `status=active`; later calls **re-activate** (refresh creds) while `approval=approved`, `now < grant_expires_at`, and lifecycle not `expired` | **`grant_hours`** → `grant_expires_at` (from approve) |
| **Trusted Action** | **`dispatch`** same `execution-id` | **Once** per row — successful dispatch transitions `status` → **`dispatched`**; params/mode/reason frozen at **create**                                                      | Must happen before **`dispatch_expires_at`**          |

**TA second `run <same-uuid>`:** **409** `already_dispatched` (or `conflict`) — the execution id is the ticket for **one** run. Failed run (`failed` / `timed_out`) does **not** re-open dispatch on the same id; open a **new** `run <action>` (new execution uuid) if policy allows.

**Parity summary:** grant window = “use this **same** break-glass request many times (activate)”; dispatch window = “start **one** TA run for this execution id before the deadline.”

Update glossary **`dispatch_hours`**: one dispatch per execution, not N runs per uuid.

### Approval decision pipeline

`POST …/approve|reject` — **empty body** (no comment).

1. Row not terminal.
2. Go: **`reviewer`** uid, self-review vs tier (`reviewer == operator`).
3. Directory load.
4. Rego: title bands, optional country, root chain.
5. Set `approval`, **`reviewer`**, **`reviewed_at`**, post-approve deadline (`grant_expires_at` or `dispatch_expires_at` from catalog hours). **`status` stays `pending`**. Further approve/reject → **409**. Activate/dispatch rejected if past post-approve deadline (or approve if past **`request_expires_at`** while `approval=pending`).

**`--reviewer`** list filter: matches **`reviewer`** for approve **or** reject.

### `approval_hint`

Include: **environment** (short tier), **deployment name**, **target**, **operator** (requester UID), **reason**, TA (+ params) or break-glass **profile**; laptop lines with **`deployment/id`**; boundary lines with **id only**. Boundary: any target session in that deployment may approve any pending row in the deployment (laptop still uses deployment prefix).

## Row model and state transitions

### Two columns (both pillars) — contract

| Column         | Meaning                                            | Values                                    | Never                                                          |
| -------------- | -------------------------------------------------- | ----------------------------------------- | -------------------------------------------------------------- |
| **`approval`** | Workflow + audit (`--approval` filter)             | `none`, `pending`, `approved`, `rejected` | `expired`                                                      |
| **`status`**   | **Execution lifecycle** (request → use → terminal) | see tables below                          | copies `approval` wording except shared `rejected` / `expired` |

**Design rule:** time moves **`status`** to `expired`; **`approval` + `reviewer` + `reviewed_at`** record the peer outcome so you can query `approval=approved` even when `status=expired` (approved but never activated/dispatched).

Do **not** use lifecycle `status=approved` or `pending_approval`. After peer approve, **`approval=approved`** and **`status=pending`** until activate/dispatch.

### Break-glass — target (pre-production; no `denied`)

| Moment                                    | `approval` | `status`       | Deadlines                             |
| ----------------------------------------- | ---------- | -------------- | ------------------------------------- |
| Create                                    | `pending`  | `pending`      | `request_expires_at`                  |
| Approve (HTTP only)                       | `approved` | **`pending`**  | + `grant_expires_at`                  |
| Reject                                    | `rejected` | **`rejected`** | —                                     |
| First / re- **activate**                  | `approved` | **`active`**   | `activate_events[]`; credential clock |
| Request window ended                      | `pending`  | `expired`      | —                                     |
| Grant window ended (no or after activate) | `approved` | `expired`      | —                                     |

**Delete entirely:** auto-approve on create, `BreakglassAutoApprover`, POC **`status=active` on approve**, lifecycle value **`denied`**.

### Trusted Actions — target

| Moment                                            | `approval`              | `status`                             | Deadlines                         |
| ------------------------------------------------- | ----------------------- | ------------------------------------ | --------------------------------- |
| Create (`run <action>`)                           | `pending`               | `pending`                            | `request_expires_at`              |
| Approve                                           | `approved`              | **`pending`**                        | + `dispatch_expires_at`           |
| Reject                                            | `rejected`              | **`rejected`**                       | —                                 |
| **First** dispatch (`run <uuid>`) — **only once** | `approved`              | **`dispatched`**                     | `dispatched_at`; repeat → **409** |
| Run complete                                      | `approved`              | `succeeded` / `failed` / `timed_out` | —                                 |
| Window expired                                    | `pending` or `approved` | `expired`                            | —                                 |

Same **`approval`** column, **`reviewer`** / **`reviewed_at`**. List/history: **`--approval`**, **`--reviewer`**, **`--status`**.

## Execution after approval

**Decision (product/engineering):** approval records a **decision only**. It does not start TA work or break-glass credentials.

| Pillar         | After peer approve                                                            | Requester explicitly                             |
| -------------- | ----------------------------------------------------------------------------- | ------------------------------------------------ |
| Break-glass    | `approval=approved`, **`status` still `pending`**, **`grant_expires_at`** set | `zoa breakglass activate <id>` → `status=active` |
| Trusted Action | `approval=approved`                                                           | **New explicit step** (see below)                |

**Remove** paths that **auto-dispatch** or self-invoke Worker solely because `approval` flipped to `approved`. Rationale: the requester may choose **when** to run after approval (maintenance window, presence on boundary, etc.); auto-run on approve is surprising operationally — same rationale as break-glass **activate**.

### Remove Worker auto-dispatch (not the whole Worker)

**Implemented (do not resurrect):** an older design had reconciler **`dispatchApproved`** + Worker **`route=execute`**. That path was **removed**; [worker-routes.md](worker-routes.md) now documents **`expireApprovalExecutions`** and API-only dispatch.

| Remove / change                                                                               | Keep on Worker                                                                                                      |
| --------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------- |
| **`dispatchApproved`** fan-out and **`route=execute`** self-invoke **for peer-approved rows** | **`pollAsyncJobs`**, **`timeoutDispatched`**, TA/BG **GC**, **reaper**, break-glass expire                          |
| Using lifecycle `status=approved` as a queue for automatic execution                          | `execute` route only if we still need it for non-approval paths (likely **delete** once all dispatch is API-driven) |
| TA flow: `approval=approved` → Worker dispatch                                                | TA flow: `approval=approved` → wait → **API dispatch** on explicit requester action                                 |

After the epic, **peer-approved TAs dispatch only when the requester calls the API** (from boundary via **`zoa action run <execution-uuid>`** — same shape as `get` / `logs`; see [Dual-mode `zoa action run`](#dual-mode-zoa-action-run-catalog-create-vs-approved-dispatch)). Worker remains for async Job polling and hygiene — not for “someone approved, surprise execution.”

### DynamoDB and Terraform (no approval-specific GSI)

Peer approval does **not** add a DynamoDB GSI on an `approval` attribute. Existing GSIs are enough:

| GSI                                                             | Role with approval epic                                                                                                                                                                                        |
| --------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **`target-status-index`** (`targetCluster` + `targetStatusKey`) | Worker **expire** scans `status=pending` and `status=active` per target; sort key suffix must track the **active clock** (see [§2 targetStatusKey](#2--targetstatuskey--worker-gc-pending-with-two-meanings)). |
| **`date-bucket-index`**                                         | CLI list/history; `--approval` / `--reviewer` as **`FilterExpression`** (no new index).                                                                                                                        |
| Table PK                                                        | Approve/reject/dispatch: **`GetItem` + conditional `UpdateItem`** on `executionId` / `requestId`.                                                                                                              |

**Who writes `status` vs `approval`:**

| Transition                                         | Component                                                                                                     |
| -------------------------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| `approval` → `approved` / `rejected`               | **Access** or **API** (HTTP approve/reject)                                                                   |
| `status` → `active` / `dispatched` / run terminals | **API** (activate, dispatch)                                                                                  |
| `status` → **`expired`**                           | **Worker** (`expireApprovalBreakglass`; TA **`expireApprovalExecutions`**) — **`approval` unchanged** (audit) |
| **`targetStatusKey`**                              | **API** on approve (recalc suffix); **API** on activate/dispatch/terminal transitions; **Worker** on expire   |

**Legacy `dispatchApproved`** queried `target-status-index` with lifecycle **`status=approved`** — delete with auto-dispatch; **no replacement GSI**.

| Operation                                       | Mechanism                                                                                                  |
| ----------------------------------------------- | ---------------------------------------------------------------------------------------------------------- |
| Approve / reject                                | `GetItem` + `UpdateItem` on table PK (`executionId` / break-glass `requestId`)                             |
| Fleet / history with `--approval`, `--reviewer` | Existing **`date-bucket-index`** + `FilterExpression` (same pattern as target/status/action filters today) |

**Seaplane Terraform (shipped on approval branch):** central **`ZOA_APPROVAL_*`**, derived **`ZOA_APPROVAL_DIRECTORY_*`**, S3 read IAM on **Access** and **API** only (not Worker). Execution items carry **`approval`** + clock fields in application schema; **no table/GSI change** for v1. **Access:** `EXECUTION_TABLE` env + DynamoDB IAM when `executions_table_name` is set — laptop **`zoa action approve|reject <deployment>/<id>`** uses `ApproveExecutionRequest` in `access_breakglass.go`. **ADR + module comments** — [Seaplane ADR and module comments](#seaplane-adr-and-module-comments-rosa-seaplane) (some seaplane docs may still lag until merged).

### TA requester UX (SRE-simple: id only on the second step)

**Problem:** Re-typing action name, target, params, and reason on execute is error-prone and unlike break-glass (`activate <id>` only).

**Flow:**

1. **First `zoa action run <action> …`** (catalog create): if catalog **`authorization.approval`** is a **peer object** (not `none`), API **creates** execution row (`approval=pending`, lifecycle **not** dispatched), returns **`approval_required`** with `execution_id` and **`approval_hint`** lines (approver + requester). If catalog has **`approval: none`**, create dispatches as today (`approval=none`).
2. Requester asks peers **out-of-band** (no notifier in v1); peers run pillar approve commands (`zoa action approve …` / `zoa breakglass approve …`).
3. **Second step — same subcommand as create, but positional is the execution UUID** (parallel to `zoa action get <execution-id>`):

```bash
zoa action run fa65418c-f4eb-4f5c-8314-baaeb695ba7d
```

**HTTP (API Lambda only, same as today’s `run`):** `POST /api/v0/trusted-actions/runs/{id}/dispatch`. Not triggered by Worker.

Break-glass analogue: `request` → approve → **`activate <id>`**; TA analogue: `run <action>` (create) → approve → **`run <execution-uuid>`** (dispatch).

Full CLI/API contract: [Dual-mode `zoa action run`](#dual-mode-zoa-action-run-catalog-create-vs-approved-dispatch).

## Dual-mode `zoa action run` (catalog create vs approved dispatch)

**Decision (epic):** keep a **single** subcommand — `zoa action run` — with **two modes** chosen by the **first positional argument**:

| Mode                  | First positional                                | Meaning                                          | HTTP                                              |
| --------------------- | ----------------------------------------------- | ------------------------------------------------ | ------------------------------------------------- |
| **Catalog create**    | TA **name** (`snake_case`, e.g. `get_resource`) | New execution (may stop at `approval_required`)  | `POST /api/v0/trusted-actions/{action}/run`       |
| **Approved dispatch** | **Execution UUID**                              | Continue a row already created and peer-approved | `POST /api/v0/trusted-actions/runs/{id}/dispatch` |

This matches how SREs already use the action pillar: **`get` / `output` / `logs` / `download` take `<execution-id>` as the only positional**. Second-step TA uses the same id-in-hand ergonomics without a new verb or `--execution-id` flag.

**No separate `zoa action dispatch` in v1** — avoid two ways to do the same thing in docs and hints.

### Disambiguation rule (CLI)

1. Parse exactly **one** positional argument (same arity as today for catalog create; reject `len(args) > 1` unchanged).
2. If the positional matches a **canonical execution UUID** → **dispatch mode**. Use the same predicate as today’s audit/ID hygiene: RFC-4122 shape, case-insensitive hex (`^[0-9a-f]{8}-…-{12}$`), e.g. `internal/cli/audit_path.go` / `github.com/google/uuid` parse.
3. Otherwise → **catalog create mode** — positional is the **action name**; must exist in `actions.Get(name)`.

**Why this does not collide with catalog names**

- Conformance already requires TA **`Name` in snake_case** (underscores, lowercase letters/digits) — not UUID-shaped strings (`pkg/actions/conformance_test.go`).
- **v1 guardrail:** add conformance assertion: action name **must not** parse as a UUID (belt-and-suspenders so a future typo cannot register `deadbeef-dead-beef-dead-beefdeadbeef` as an action).

**Missing positional**

- Today: `missing action name` + hint to use `--reason` and `zoa action catalog`.
- Epic: extend message — _“usage: `zoa action run <action> --reason …` **or** `zoa action run <execution-id>` after peer approval”_ (wording TBD; keep one screenful).

### Mode A — catalog create (behavior **unchanged**)

Applies when the first positional is **not** a UUID.

| Area               | Contract                                                                                                                                                                |
| ------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Positional         | Required **action name** (catalog).                                                                                                                                     |
| **`--reason`**     | Required via flag or `ZOA_REASON` / env per `reason.Resolve` — **unchanged**.                                                                                           |
| **TA param flags** | `parambind.RegisterTAParamFlags` + `--param` — **unchanged**.                                                                                                           |
| **Modifiers**      | `--force`, `--dry-run`, `--timeout`, `--execution-mode`, `--no-wait`, `--wait`, wait timeouts — **unchanged** (see `internal/cli/parambind/runFlagDocs`).               |
| Validation order   | Same as `runAction` today: client → `reason.Resolve` → `parambind.ToAPIParams` → `client.Dispatch(ctx, action, req)`.                                                   |
| Shell completion   | **Unchanged:** `ValidArgsFunction` suggests **catalog action names** when completing the first positional; `--param` completion still requires the action name in args. |
| Regression         | Existing `internal/cli/action_run*_test.go` and API run tests must pass **without** behavior change for catalog invocations.                                            |

### Mode B — approved dispatch (new)

Applies when the first positional is an **execution UUID**.

| Area                                    | Contract                                                                                                                                                                                                                                                                                                                                                                      |
| --------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Positional                              | **Only** the execution id — no action name on the command line.                                                                                                                                                                                                                                                                                                               |
| HTTP                                    | `POST /api/v0/trusted-actions/runs/{id}/dispatch` with **empty or minimal JSON body** (optional wait overrides only if we add them server-side later; v1 prefer row-stored execution mode).                                                                                                                                                                                   |
| **`--reason`**                          | **Do not call** `reason.Resolve`. If `--reason` (or reason env) is set → **fail fast** with a clear error: _reason is already stored on the execution; omit --reason when re-running by id_.                                                                                                                                                                                  |
| **TA param flags**                      | **Reject** if any catalog parameter would be sent: dedicated flags (`--resource`, `-n`, …), or any `--param`. Error: _params are frozen on the execution; use `zoa action run <action> …` for a new attempt_. Implementation: after `cmd.Parse`, scan “would this produce non-empty `ToAPIParams`?” or explicitly reject `len(opts.params) > 0` and non-default bound fields. |
| **`--force`**                           | **Reject** in v1 — cooldown/concurrency were evaluated at create; dispatch must not silently bypass via a second verb. Message points to create-time `--force` if policy allowed.                                                                                                                                                                                             |
| **`--dry-run`**                         | **Reject** — row already records dry-run intent.                                                                                                                                                                                                                                                                                                                              |
| **`--timeout`**, **`--execution-mode`** | **Reject** — use values persisted on the execution row (create-time overrides already stored).                                                                                                                                                                                                                                                                                |
| **Wait / output flags**                 | **Allow** — same post-dispatch UX as catalog run: `--no-wait`, `--wait`, `--wait-timeout`, `--wait-poll-interval`, global `-o json`. Reuse `poll` + `printRunResult` after dispatch returns (mirror sync/async branches in `runAction`).                                                                                                                                      |
| Client API                              | New method e.g. `DispatchExecution(ctx, id, waitOpts)` → hits `…/runs/{id}/dispatch`; **do not** call `Dispatch(ctx, action, req)` with a fake action name.                                                                                                                                                                                                                   |
| Shell completion                        | When the user is completing a **UUID-shaped** prefix on the first positional, **do not** offer catalog action names (return no completions or file-comp off). UUID completion is **not** required (same as `zoa action get <id>` today).                                                                                                                                      |
| Boundary                                | **API Lambda only** (same as `zoa action run <action>` today) — dispatch requires `ZOA_API_URL` / boundary session.                                                                                                                                                                                                                                                           |

### API handler — `POST …/runs/{id}/dispatch`

Thin handler; heavy logic shared with create path after the row exists:

1. `Get` execution by `{id}`; 404 if missing.
2. **`approval` must be `approved`**; else **409** — `approval_pending` if `approval=pending`, `approval_rejected` if `approval=rejected` (mirror break-glass activate).
3. **`status` must still be `pending`** (pre-dispatch); if already **`dispatched`** or terminal → **409** `already_dispatched`.
4. **`now < dispatch_expires_at`**; else **410** `dispatch_expired`.
5. **Requester identity** — same operator/session rules as break-glass activate (`operator` from SigV4/identity bridge must match row operator unless catalog/policy says otherwise).
6. **Params / action / reason** — read **only** from the row; optional integrity check (params hash) if stored at create.
7. Call shared **`dispatchExecution`** for sync vs async — **no** Worker auto-invoke; **one** successful dispatch per `executionId` (conditional write `pending` → `dispatched`).
8. Return same response shape as create+run where possible so CLI wait/poll code paths stay one implementation.

**Break-glass `POST …/activate` (epic):** require **`approval=approved`**; **409** `approval_pending` / `approval_rejected` otherwise; **410** `grant_expired` past `grant_expires_at`; allow activate when **`status` is `pending` or `active`** (re-activate). Remove POC rule that required `status=active` before first activate.

### `approval_hint` and operator copy

On **`approval_required`** (create response), include at minimum:

```text
After approval: zoa action run <execution-id>
Peer (laptop):  zoa action approve <deployment>/<execution-id>
Peer (boundary): zoa action approve <execution-id>
```

Requester hint uses **`run <uuid>`** (no `--execution-id`, no action line).

### Tests required before merge (SRE UX regressions)

| Test                                        | Expectation                                                 |
| ------------------------------------------- | ----------------------------------------------------------- |
| Catalog `run <action>` without reason       | Still fails with existing reason error (not dispatch path). |
| Catalog `run <action> --reason …`           | Unchanged success/approval_required paths.                  |
| `run <valid-uuid>` with no extra flags      | Calls dispatch endpoint; **no** reason error.               |
| `run <valid-uuid> --reason X`               | CLI error before HTTP (dispatch mode).                      |
| `run <valid-uuid> --resource …` / `--param` | CLI error before HTTP.                                      |
| `run <valid-uuid> --wait` / `--no-wait`     | Allowed; same wait semantics as after normal run.           |
| `run not-a-uuid-unknown`                    | `action_not_found` / unknown action (API), not dispatch.    |
| Conformance                                 | No registered action name is UUID-shaped.                   |

### What we intentionally do **not** do

- No **`run --execution-id`** as the primary interface (worse help/completion; flag/order ambiguity).
- No **reusing** `POST /trusted-actions/{action}/run` for dispatch (avoids wrong `{action}` in URL, reason/params validation, and cooldown paths).
- No **silent ignore** of forbidden flags in dispatch mode — always **explicit errors** so SREs know they mixed create and continue flows.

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

### HTTP: shared approval code, pillar-nested routes

**Code:** one **`pkg/approval`** implementation for peer policy + decision; **thin HTTP adapters** per pillar (no UUID table probe).

**Resolved routes** (mirror existing URL families in `pkg/api/paths.go` — same on **Access** and **API** where approve is supported):

| Pillar         | Approve                                          | Reject                                          | Requester continue (post-approve)                        |
| -------------- | ------------------------------------------------ | ----------------------------------------------- | -------------------------------------------------------- |
| Break-glass    | `POST /api/v0/breakglass/requests/{id}/approve`  | `POST /api/v0/breakglass/requests/{id}/reject`  | `POST /api/v0/breakglass/requests/{id}/activate` (today) |
| Trusted Action | `POST /api/v0/trusted-actions/runs/{id}/approve` | `POST /api/v0/trusted-actions/runs/{id}/reject` | `POST /api/v0/trusted-actions/runs/{id}/dispatch`        |

Body for approve/reject: **empty** (no comment). **TA dispatch** is boundary/API-only (not Access), paired with CLI `zoa action run <execution-uuid>` — see [Dual-mode `zoa action run`](#dual-mode-zoa-action-run-catalog-create-vs-approved-dispatch).

**Metrics:** extend `pkg/metrics/routes.go` templates for `…/requests/{id}/approve|reject` and `…/runs/{id}/approve|reject|dispatch` (same pattern as `…/activate`).

**Migration:** deprecate shared `POST /api/v0/approve/{id}` and `/reject/{id}` after pillar routes ship; do **not** add `/api/v0/approvals/{kind}/…` (rejected — does not match existing API layout).

**Do not** retain break-glass-first UUID probe as the long-term contract.

### Inspection before approve

| Pillar      | Today / proposed                                         |
| ----------- | -------------------------------------------------------- |
| Break-glass | `zoa breakglass get <id>`                                |
| TA          | `zoa action get <execution-id>` (after pillar migration) |

No separate `zoa approval show` unless we later unify output — avoid a third command tree unless unified UX wins.

## Authorization policy

**One Rego module** — single `allow`. **Go** handles row state and **who may self-review**; Rego rules are gated by **`input`** flags (not separate policy files).

**Actors (naming):** row **`operator`** = who requested; authenticated **`reviewer`** = who calls approve/reject (persisted as row **`reviewer`** + **`reviewed_at`**).

**Go (before Rego):**

1. Row gates — `approval=pending`, `request_expires_at`, etc.
2. Resolve **`reviewer`** from identity bridge. If **`reviewer == operator`**: allow only if **`ZOA_APPROVAL_ALLOW_SELF_APPROVAL`** **or** `reviewer ∈ ZOA_APPROVAL_E2E_OPERATOR_UIDS`; else **403** `self_approval_not_allowed`.
3. Build **`input`** (`operator`, `reviewer`, directory, catalog, env flags) and **eval Rego once**.

```mermaid
flowchart TD
  A[POST approve or reject] --> B[Go: row gates]
  B --> C{reviewer == operator?}
  C -->|yes| D{ALLOW_SELF or E2E operator UID?}
  D -->|no| X[403]
  D -->|yes| E[Rego eval once]
  C -->|no| E
  E --> F{allow?}
  F -->|yes| G[write approval + reviewer + reviewed_at]
  F -->|no| H[403 policy_denied]
```

### Rego `input` flags (Go-computed)

| Field                                                       | Meaning                                                                                                                   |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| `self_review`                                               | `reviewer == operator`                                                                                                    |
| `reviewer_is_e2e_operator`                                  | `reviewer ∈ ZOA_APPROVAL_E2E_OPERATOR_UIDS`                                                                               |
| `enforce_reviewer_directory`                                | `ENFORCE_REVIEWER_DIRECTORY ∧ !skip_directory`                                                                            |
| `enforce_reviewer_root_chain`                               | `ENFORCE_REVIEWER_ROOT_CHAIN ∧ !skip_root`                                                                                |
| `peer.enforce_title`                                        | `ENFORCE_REVIEWER_TITLE ∧ !skip_title` and resolved `required_title` non-empty                                            |
| `peer.enforce_country`                                      | country gate active when tier + catalog + `REQUIRED_COUNTRY` set                                                          |
| `skip_directory`, `skip_title`, `skip_root`, `skip_country` | Set in Go: **e2e self** skips all four; otherwise each skip when **tier off** or **matching catalog `checks.*` is false** |

**E2E self:** Go returns **allow** before Rego (all skips true). **No operator/requester** directory or title denies — policy evaluates **reviewer only** on peer approve.

### Why `ZOA_APPROVAL_E2E_OPERATOR_UIDS`?

|            | **`ALLOW_SELF_APPROVAL`** | **`E2E_OPERATOR_UIDS`**                   |
| ---------- | ------------------------- | ----------------------------------------- |
| **Who**    | Humans                    | Prow session uid **`seaplane-e2e`**       |
| **Config** | per-env                   | **`config/defaults.yaml`** once, all envs |
| **Go**     | `reviewer == operator` OK | same on int/stage/prod when humans cannot |
| **Rego**   | normal checks per flags   | **not reached** — Go fast path on self    |

### Title and manager rules

**`peer.required_title`** — IC keywords from **`ResolvePeerPolicy`** (catalog `title` + `title_level` + `ZOA_APPROVAL_TITLE_MIN_LEVEL_*`). Lookup **`directory[reviewer].title`** only (never HTTP body).

**Allowed env band keywords** (one value, or comma-separated list — parsed in `pkg/approval/rego/policy.rego`):

| Band                   | Meaning                                                                                                                         |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| `associate`            | Substring match on reviewer title (`Associate …`).                                                                              |
| `standard`             | Exact IC titles only: `Software Engineer`, `Site Reliability Engineer`, `Quality Engineer` (no “Senior”/“Principal” in string). |
| `senior`               | Rank ≥ Senior IC (excludes Senior Principal / Senior Distinguished phrasing).                                                   |
| `principal`            | Rank ≥ Principal IC (excludes Senior Principal).                                                                                |
| `senior_principal`     | Rank ≥ Senior Principal IC (`senior-principal` normalized in Go).                                                               |
| `distinguished`        | Rank ≥ Distinguished Engineer.                                                                                                  |
| `senior_distinguished` | Rank ≥ Senior Distinguished (`senior-distinguished` normalized in Go).                                                          |

Higher bands satisfy lower minima (e.g. `principal` accepts Principal or Senior Principal titles). Defaults in `pkg/config` if unset: both floors `principal`.

| Review kind                             | Rule                                                                                                                                                                                                                          |
| --------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Peer** (`reviewer ≠ operator`)        | Directory, title (IC bands; **people manager** may bypass title floor), root chain, country — each active only when catalog `checks.*` ∧ matching `ZOA_APPROVAL_ENFORCE_REVIEWER_*` (and country value when wired).             |
| **Self** (human, `ALLOW_SELF_APPROVAL`) | Go permits `reviewer == operator`; Rego runs the **same** enforce gates as peer (directory, title with `is_self` title rules, root chain, country). **`ALLOW_SELF_APPROVAL`** is not a bypass of `ENFORCE_REVIEWER_*`.          |
| **E2E self**                            | Go **allow** before Rego when `reviewer ∈ ZOA_APPROVAL_E2E_OPERATOR_UIDS` and `reviewer == operator` — skips directory/title/root/country even when enforce flags are on. Does not bypass when that uid approves another row. |

**`is_people_manager(title)`** (Rego): management titles (e.g. **Director**, **Manager** patterns) — IC “Principal Software Engineer” is not a manager.

Elevated BG / high-risk TA use **`title_level: strict`**; read/write profiles typically **`default`**. Conformance enforces this in `pkg/breakglass` / `pkg/actions`.

IC ladder reference for authors (optional broader eph bands): Associate\* → SWE / SRE / QE\* → Senior\* → Principal IC\* → … (see `directory.json` / `Documents/ai/ldap.json`). **Destructive TAs** limited by **which actions exist / run e2e in which env**, not approval env vars.

Audit: directory provenance in logs; row stores **`reviewer`** / **`reviewed_at`** only.

## CI and test identities

| Actor              | Self-approve (Go)                             | Rego                                                       |
| ------------------ | --------------------------------------------- | ---------------------------------------------------------- |
| Human              | `ALLOW_SELF_APPROVAL` on ephemeral            | full checks per flags                                      |
| **`seaplane-e2e`** | always (`E2E_OPERATOR_UIDS`) on **self** only | Go fast path — skips directory, title, root_chain, country |

Workflow e2e may run on **integration/stage/prod** to validate approve HTTP; humans still use **peer** approve there.

### E2E expectations (functional suite)

- Happy path: `zoa action run` → `zoa action approve` → explicit dispatch; `zoa breakglass request` → `zoa breakglass approve` → `zoa breakglass activate`.
- **Dual surface:** at least one spec approves from **laptop via Access** (compound `deployment/id`); at least one from **boundary via API** pillar commands.
- Assert **`approval_hint`** on `approval_required` responses; assert approve alone does **not** dispatch TA.
- Negatives: dispatch before approve, invalid id; self-approve **rejected** when environment is production-class; self-approve **allowed** in ephemeral when configured.
- Regression: profiles/actions with **`approval: none`** **never** call approve HTTP (no auto-approve; dispatch/activate immediately). E2E peer path uses a catalog entry with a **peer object**, not `none`.

### Observability (regional)

- EMF/Prometheus on Access and API: approval outcomes by pillar, `policy_denied`, `directory_load_error` (names TBD).
- **rosa-seaplane** `alerting-rules` PrometheusRule CRs; promtool / e2e-monitoring where applicable.
- IC can correlate approval and directory failures in Thanos/Grafana.

## Delivery workstreams (ROSAENG-60292)

Suggested dependency order: **internal directory (4)** → parallel **pillar CLI (1)**, **seaplane infra (3)**, **core (2)** → **steady-state docs (5)** with 1+2+3+4 → **e2e (6)** and **observability (7)** with core.

### 1 — CLI pillar alignment (`rosa-hyperfleet-zoa`) — **done on `main`**

**Shipped:** **`zoa action …`** pillar; **`zoa session …`** / **`zoa breakglass …`**; pillar **approve/reject** (Access + API); dual-mode **`zoa action run <uuid>`** dispatch (`execution_approval.go`, `action_run.go`). Root **`zoa runs`** removed (78404).

### 2 — Approval core (`rosa-hyperfleet-zoa`)

**Shipped:** **`pkg/approval`** (S3 directory load, `ResolvePeerPolicy`, embedded Rego, `Engine` for pillar approve/reject). Peer catalog **`checks`**; tier from **`ZOA_ENVIRONMENT`** + **`ZOA_APPROVAL_ENFORCE_*`**. **Remaining:** broader TA peer coverage, peer-path e2e, optional metrics.

### 3 — Seaplane infrastructure (`rosa-seaplane`)

**Implemented on `feat/approval-workflow`:** `environment_short`, `zoa_approval_*` in config/render; `approval-directory.tf` on **zoa-lambda** + **zoa-access**; provision scripts read central SSM `root_approver_uids`; MC/RC pipeline JSON → `TF_VAR_*`.

**Still open on seaplane side:** merge branch; refresh [Seaplane ADR and module comments](#seaplane-adr-and-module-comments-rosa-seaplane) on `main` where Worker/dispatch wording is stale.

**DynamoDB:** no new GSI for approval (see [DynamoDB and Terraform](#dynamodb-and-terraform-no-approval-specific-gsi)).

#### Seaplane ADR and module comments (`rosa-seaplane`)

These files on **`upstream/main` still describe the approval seed** (Worker auto-dispatch, root **`zoa runs`**, lifecycle **`status=approved`** queue). Update them on **`feat/approval-workflow`** so Seaplane docs match **`rosa-seaplane-zoa`** behavior and this proposal — **comments only** in `dynamodb.tf` (no table/GSI resource changes).

| File                                                                                                                                                                    | What is wrong today                                                                                    | What to say instead                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [`docs/design/zoa-architecture.md`](https://github.com/openshift-online/rosa-seaplane/blob/main/docs/design/zoa-architecture.md) — Worker reconciler bullet (~line 223) | “Self-invoke fan-out for `status=approved` … peer approval … v1 TAs without peer policy auto-dispatch” | **Peer approval (epic):** when catalog **`authorization.approval`** is a peer object, **create does not dispatch**; peers use pillar **`approve`/`reject`** (Access laptop, API boundary). **Only the row `operator`** runs the mutating step: **TA** — second **`zoa action run <execution-uuid>`** (dispatch mode on API); **break-glass** — **`zoa breakglass activate <request-id>`**. **No** Worker **`dispatchApproved`** and **no** self-invoke on lifecycle **`status=approved`** for peer-approved rows (`approval=approved` keeps **`status=pending`** until dispatch/activate). Catalog **`approval: none`** → fast path on API (no peer HTTP). Directory env on **Access + API only** (not Worker) — link [Approval directory → Lambda environment](https://github.com/openshift-online/rosa-seaplane/blob/main/docs/design/zoa-architecture.md#approval-directory--lambda-environment-seaplane-terraform). |
| [`terraform/modules/zoa/dynamodb.tf`](https://github.com/openshift-online/rosa-seaplane/blob/main/terraform/modules/zoa/dynamodb.tf) — executions table header comments | `CLI: zoa runs [filters]`                                                                              | `CLI: zoa action list\|history [filters]` (ROSAENG-78404; root **`zoa runs`** removed).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| Same file — `target-status-index` reconciler bullet                                                                                                                     | `finds dispatched/approved executions`                                                                 | `finds **dispatched** executions` for poll/timeout paths; **delete** the legacy “approved queue” wording — peer approve does **not** enqueue Worker dispatch via GSI (`target-status-index` is still lifecycle **`status`**, not column **`approval`**).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| Same file — concurrency limiter bullet                                                                                                                                  | `counts active (dispatched+approved)`                                                                  | After epic code lands: active TA rows are **`dispatched`** (and sync paths that never used Worker queue). Do **not** document lifecycle **`status=approved`** as a Worker-driven dispatch queue. If limiter code still counts legacy `approved` until zoa removes it, fix **code + comment together** in the same PR.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |

**Optional same pass:** grep **`rosa-seaplane`** for `zoa runs`, `dispatchApproved`, `status=approved` auto-dispatch, and `auto-approve on create` in module READMEs under `terraform/modules/zoa-lambda` / `zoa-access` — align or point to ZOA [`approval-workflow.md`](approval-workflow.md) once rewritten.

**Done when:** `upstream/main` diff for these paths reflects v1 approval; no contradiction with [Worker and TA](#worker-and-ta-auto-dispatch) and [§8 seed cleanup](#8--seed-cleanup-checklist-pre-production-no-compat) in zoa.

### 4 — Internal directory (`rosa-seaplane-internal`)

**Interim only:** central account-regional S3, hand-maintained `directory.json`, bucket policy (`*-zoa-lambda` RC+MC, `*-zoa-access-lambda` RC only), SSM `root_approver_uids` only. **Done when:** control-account apply creates bucket + object + SSM.

### 5 — Steady-state documentation (cross-repo)

Operator docs only in shipping repos:

- **rosa-seaplane-zoa:** `approval-workflow.md`, cli-reference, api-reference, worker-routes, lambda-model, execution guides.
- **rosa-seaplane:** [`docs/design/zoa-architecture.md`](https://github.com/openshift-online/rosa-seaplane/blob/main/docs/design/zoa-architecture.md) (platform ADR), plus **`terraform/modules/zoa/dynamodb.tf`** inline comments — see [Seaplane ADR and module comments](#seaplane-adr-and-module-comments-rosa-seaplane).

**No** internal proposal in operator paths. Covers pillar approve/reject, two-step TA, no Worker auto-dispatch, no notifiers, hints, environment/self-approval. Closes when 1–4 ship.

### 6 — E2E

As [E2E expectations](#e2e-expectations-functional-suite).

### 7 — Observability

As [Observability](#observability-regional).

## Implementation phases (suggested)

1. **Terraform (internal):** central S3 (+ Git JSON); SSM `root_approver_uids`; cross-account bucket policy.
2. **Terraform (seaplane):** doc-only — [ADR + `dynamodb.tf` comments](#seaplane-adr-and-module-comments-rosa-seaplane); then SSM → `ZOA_APPROVAL_ROOT_APPROVER_UIDS`, bucket env, IAM central S3 read.
3. **Pillar CLI:** **done** on main (`zoa action` list/history; no root `zoa runs`).
4. **`pkg/approval` + HTTP/CLI:** pillar approve/reject on Access and API; deprecate UUID probe; `approval_hint`.
5. **TA schema + Worker:** `approval` column; remove `dispatchApproved`; dual-mode `zoa action run` + `…/runs/{id}/dispatch`.
6. **Catalog + env merge:** overrides and self-approval rules by tier; conformance tests.
7. **E2E + observability +** sync [approval-workflow.md](approval-workflow.md) for operators.

## Story-ready clarifications (gaps closed for implementers)

### 1 — When does create return `approval_required`?

| Effective policy                                                                           | TA `run <action>`                                                                                    | BG `request`                                     | Row at create      | HTTP                                                                                                  |
| ------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------- | ------------------------------------------------ | ------------------ | ----------------------------------------------------------------------------------------------------- |
| **Workflow applies** — catalog **`authorization.approval` ≠ `none`** (peer object present) | Create execution **`approval=pending`**, **`status=pending`**, `request_expires_at`; **no dispatch** | Same                                             | `approval=pending` | **201** + body with **`approval_required: true`**, `execution_id` / `request_id`, **`approval_hint`** |
| **Fast path** — catalog **`authorization.approval: none`**                                 | Create + **dispatch in same flow as today** (sync/async)                                             | Create; **no** approve step; **`approval=none`** | `approval=none`    | **201/202** as today — **no** `approval_required`                                                     |

**Rule:** `approval.NeedsWorkflow` is **true iff** parsed `approval` is a **peer object** with **`checks`**, not `none`. Tier env (`ZOA_APPROVAL_ALLOW_SELF_APPROVAL`, `ZOA_APPROVAL_ENFORCE_REVIEWER_*`, title min levels) is evaluated **only on approve/reject** when workflow already applies. Most TAs stay **`approval: none`**; shipped break-glass profiles require peer.

### 2 — `targetStatusKey` / worker GC (pending with two meanings)

**No new DynamoDB index.** Only correct **`targetStatusKey`** maintenance and worker cutoff logic.

Dynamo **`target-status-index`** uses `targetStatusKey = "<status>#<RFC3339 suffix>"`.

| Row state              | `status`                              | `approval` | Suffix in GSI key (must match)                                | Worker expire when                            |
| ---------------------- | ------------------------------------- | ---------- | ------------------------------------------------------------- | --------------------------------------------- |
| Awaiting peer          | `pending`                             | `pending`  | **`request_expires_at`**                                      | `now > request_expires_at` → `status=expired` |
| Approved, not executed | `pending`                             | `approved` | **`grant_expires_at`** (BG) or **`dispatch_expires_at`** (TA) | `now >` that field → `status=expired`         |
| BG in use              | `active`                              | `approved` | **`grant_expires_at`**                                        | past grant → `status=expired`                 |
| Terminal               | `rejected` / `expired` / run terminal | any        | `created_at` or transition time                               | no-op                                         |

**Epic code changes (today’s gap):**

1. **On approve (API/Access):** while **`status` stays `pending`**, set **`grant_expires_at` / `dispatch_expires_at`** and **`targetStatusKey = pending#<that timestamp>`** (do not leave `pending#<request_expires_at>` after approve).
2. **Worker `expireApprovalBreakglassIfNeeded`:** for `status=pending`, choose cutoff by **`approval`** — `pending` → `RequestExpiresAt`; **`approved`** → `GrantExpiresAt` (TA: `DispatchExpiresAt` when added). **Do not** expire `pending+approved` using only `request_expires_at`.
3. Worker still **queries** `QueryByTargetAndStatus(target, pending|active)` — no query on `approval` attribute.

**Boundary reviewer, different target than grant:** **Allowed** — approve/reject only mutates **`approval`**, **`reviewer`**, **`reviewed_at`**, and post-approve expires; **no** `target_cluster` check on review. Does **not** require GSI change. Activate/dispatch still enforce **operator** target on API Lambda.

### 3 — Duplicate break-glass create (`grant_already_active`)

**Today:** second create for same operator + profile + target while an **open** grant exists → **409** `grant_already_active`.

**Product:** break-glass profiles **always** use catalog **peer workflow** (not `approval: none`). Duplicate detection does **not** include a `approval=none` branch.

**Epic rule:** treat as duplicate when same operator + profile + `target_cluster` and existing row has:

- **`approval ∈ {pending, approved}`**, **`status ∈ {pending, active}`**, and either (a) `approval=pending` and `now < request_expires_at`, or (b) `approval=approved` and `now < grant_expires_at`.

Otherwise allow new request. Hint: re-use existing id → `activate` or `get`.

### 4 — TA dispatch failure + Worker cleanup (no auto-dispatch)

**Product:** operator **`zoa action run <uuid>`** is the **only** way to start work after approval. **Delete as if never shipped:**

- Reconciler **`dispatchApproved`**, **`route=execute`** self-invoke for peer-approved rows, **`status=approved`** queue semantics for TA auto-run.
- Docs/metrics that describe “Worker runs TA after approve.”

**Dispatch transaction (happy path):** conditional `status: pending → dispatched` then run sync/async in API handler.

**Dispatch guardrails (TA):**

| Rule                        | Enforcement                                                                                                                                                                                                                                   |
| --------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Requester-only dispatch** | Identity on **`POST …/runs/{id}/dispatch`** must match row **`operator`** (same uid as catalog create). **403** `not_requester` if another principal tries `zoa action run <uuid>`. Peers may **approve**; only the requester **dispatches**. |
| **At-most-once dispatch**   | Conditional **`status: pending → dispatched`**. After success, retry **`run <uuid>`** → **409** `already_dispatched` (even if run later **failed** — open new `run <action>`).                                                                |
| **Approval gate**           | Dispatch only if **`approval ∈ {approved}`** (workflow path) or **`none`** (fast path); **409** `approval_pending` / `approval_rejected` otherwise.                                                                                           |

**Break-glass analogue:** **`activate`** only for row **`operator`** (existing pattern); peers approve, requester activates.

**Failure mid-flight:** if dispatch **fails before** transitioning to `dispatched`, row stays **`pending`** (requester may retry **`run <uuid>`** until `dispatch_expires_at`). If transition **succeeded** and run fails → **`status=failed`** (**409** `already_dispatched` on retry — open **new** `run <action>`). Document in runbooks; no Worker retry of dispatch in v1.

### 5 — Access Lambda + TA execution rows (laptop approve)

**Facts:**

- **Executions table** and **break-glass table** live in the **regional RC account** (one table per deployment, all targets).
- **Access Lambda** runs in **RC**; laptop **`zoa action approve <deployment>/<execution-id>`** hits **Access** with compound id (deployment routes SSM → Access URL).
- **MC API** does not need a separate approve path for laptop: approver uses **Access**, which **UpdateItem** on the shared RC table by `executionId` (same as break-glass approve today).

**Story 78406:** ensure Access has **`EXECUTION_TABLE`** env + IAM **GetItem/UpdateItem** on that table (mirror break-glass). **No** forward to MC API for approve/reject.

### 6 — Fast path recap

**TA:** catalog `approval: none` → row **`approval=none`**, no peer HTTP; dispatch gates accept **`approval ∈ {none, approved}`**.

**Break-glass:** **no** `approval: none` in shipped profiles — always peer workflow → **`approval=pending`** at create until approve HTTP (self-approve allowed on ephemeral tiers).

### 7 — Reject / approve HTTP errors (detail)

| Call    | Condition                                            | HTTP    | Code               |
| ------- | ---------------------------------------------------- | ------- | ------------------ |
| approve | `approval` already `approved` or `rejected`          | **409** | `already_reviewed` |
| approve | `approval=pending` and past **`request_expires_at`** | **410** | `request_expired`  |
| reject  | already `approved` or `rejected`                     | **409** | `already_reviewed` |
| reject  | `approval=pending` and past **`request_expires_at`** | **410** | `request_expired`  |
| reject  | row `status=expired`                                 | **410** | `expired`          |

Messages must say **which** (e.g. “already rejected by \<uid\>” vs “request expired while still pending approval”).

### 8 — Seed cleanup checklist (pre-production; no compat)

The **first approval-workflow seed** (docs + partial break-glass / TA hooks) is **not** the v1 product. Use this as the epic **implementation purge list**: delete or rewrite — **no** Dynamo migration, **no** compat window. When an item is **rename**, drop the POC name entirely (greenfield attrs).

**Production row fields (only):** **`approval`**, **`reviewer`**, **`reviewed_at`**, plus pillar clocks (`request_expires_at`, `grant_expires_at` / `dispatch_expires_at`). **Single** peer review — no quorum.

| POC (seed)                                          | v1 action                                                                |
| --------------------------------------------------- | ------------------------------------------------------------------------ |
| `decidedBy` / `decided_at` (JSON + Dynamo)          | **`reviewer`** / **`reviewed_at`**                                       |
| `decisionNote` on row                               | **Removed** — v1 has no approve/reject body or stored note               |
| Reject → lifecycle **`denied`**                     | **`status=rejected`** (drop `StatusDenied` / `denied` in filters and UX) |
| Approve → **`status=active`** + `approval=approved` | **`approval=approved`**, **`status=pending`** until activate             |
| Catalog `none` → auto-approve on create             | Fast path: row **`approval=none`**, no approve HTTP                      |
| Shared `/approve/{uuid}` table probe                | Pillar routes + compound id routing only                                 |
| Worker `dispatchApproved` on `status=approved`      | Requester **`zoa action run <uuid>`** dispatch only                      |

#### API and HTTP

| Item                                                                                              | Location (today)                                                                                                                                              |
| ------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Shared **`PathApprove` / `PathReject`** (`POST /api/v0/approve/{id}`, `POST /api/v0/reject/{id}`) | `pkg/api/paths.go`, `router.go`, `access.go`                                                                                                                  |
| UUID **break-glass-first** probe + TA **501**                                                     | `pkg/api/breakglass_approval.go` (`handleApproveBreakglassOrExecution`, `handleRejectBreakglassOrExecution`)                                                  |
| Approve/reject **body** `comment` / `note`                                                        | `pkg/api/breakglass_approval.go` (`approvalBody`, `decodeApprovalNote`); Access mirror `access_breakglass.go`                                                 |
| **Create-time auto-approve** when catalog skips peer                                              | `pkg/api/breakglass.go` → `ApproveBreakglassOnCreateWhenNoPeerWorkflow`                                                                                       |
| POC workflow helpers                                                                              | `pkg/api/breakglass_workflow.go` (`BreakglassAutoApprover`, `breakglassAutoApproveNote`, `BreakglassSkipsPeerApproval`)                                       |
| Inline approve/reject (replace with **`pkg/approval`** + pillar handlers)                         | `pkg/api/breakglass_service.go` (`ApproveBreakglassRequest`, `RejectBreakglassRequest`, `errBreakglassNoteRequired`, POC transition to **`active`/`denied`**) |
| List filter query **`decided_by`**                                                                | `pkg/api/breakglass.go`                                                                                                                                       |

#### Store (`pkg/store/`)

| Item                                                                                        | Location (today)                                                                 |
| ------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| **`DecidedBy`**, **`DecidedAt`**, **`DecisionNote`** on break-glass row                     | `pkg/store/breakglass.go`                                                        |
| Filter **`DecidedBy`**, **`DecidedSince`** + GSI post-filters on `decidedBy` / `decided_at` | `pkg/store/breakglass.go`                                                        |
| Lifecycle **`StatusDenied`** (`denied`)                                                     | `pkg/store/types.go` — use **`status=rejected`** (open decision #21 in this doc) |
| **`StatusPendingApproval`** (TA naming drift)                                               | `pkg/store/types.go` — reconcile with TA `approval` + `status` model in epic     |

#### Catalog types and metadata emission

| Item                                                              | Location (today)                                                                                                                                                                       |
| ----------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **`MinApprovers`**                                                | `pkg/breakglass/types.go` `Authorization.MinApprovers`                                                                                                                                 |
| **`RequireDecisionNote`**                                         | `pkg/breakglass/types.go`                                                                                                                                                              |
| CLI/catalog JSON **`min_approvers`**, **`require_decision_note`** | `internal/cli/breakglasscatalog/breakglasscatalog.go`                                                                                                                                  |
| **`NeedsApproval`** string compare (`approval != "none"`)         | `pkg/breakglass/approval.go` — replace with shared peer-object parser in **`pkg/approval`** (see [Catalog `authorization.approval`](#catalog-authorizationapproval-exactly-one-shape)) |

#### CLI and HTTP client

| Item                                                                           | Location (today)                                                                                            |
| ------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------- |
| Root **`zoa approve` / `zoa reject`**                                          | `internal/cli/root.go`, `internal/cli/breakglass.go` (`newApproveCommand`, `newRejectCommand`, `--comment`) |
| **`--decided-by`**, **`--decided-since`**                                      | `internal/cli/breakglass_list.go`                                                                           |
| Wide columns **`DECIDED_AT`**, **`DECIDED_BY`**; helpers `breakglassDecidedBy` | `internal/cli/breakglass_list.go`, `breakglass_get.go`                                                      |
| UX hints **`zoa approve <deployment>/…`**                                      | `internal/cli/breakglass_request.go`, `breakglasscatalog/markdown.go`, `breakglass.go` long help            |
| **`--wait`** / get polling **`denied`** terminal                               | `internal/cli/breakglass_get.go`, `breakglass_request.go`, `parambind` wait help                            |
| Client JSON **`decided_by`**, **`decided_at`**, list params                    | `internal/client/breakglass.go`                                                                             |

#### Worker and TA auto-run

| Item                                                          | Location (today)                                             |
| ------------------------------------------------------------- | ------------------------------------------------------------ |
| **`dispatchApproved`** + reconciler tick                      | **Removed** (not in `reconciler.go`)                         |
| Worker **`route=execute`** self-invoke for peer-approved rows | **Removed** from code + [worker-routes.md](worker-routes.md) |

#### Tests and metrics (update with epic)

| Item                                     | Location (today)                                                    |
| ---------------------------------------- | ------------------------------------------------------------------- |
| Auto-approve / synthetic approver tests  | `pkg/api/breakglass_workflow_test.go`, `breakglass_service_test.go` |
| Access approve compound id               | `pkg/api/access_breakglass_test.go`, `access_test.go`               |
| `dispatchApproved` behavior              | **Removed** — reconciler tests cover poll/timeout/expire only       |
| Audit path normalization for `/approve/` | `internal/cli/audit_test.go`; `pkg/metrics/routes.go`               |

#### Operator docs (rewrite — not incremental migration)

Replace POC narrative in:

- `docs/platform/approval-workflow.md` (primary seed doc — **replace** with v1 behavior from this proposal)
- `docs/reference/api-reference.md`, `docs/reference/cli-reference.md`
- `docs/platform/worker-routes.md`, `docs/platform/storage.md`, `docs/platform/implementation.md`
- `docs/trusted-actions/*.md`, `docs/break-glass/README.md`, `docs/guides/operator-workflow.md`

**Epic done when:** grep for seed symbols (`ApproveBreakglassOnCreateWhenNoPeerWorkflow`, `BreakglassAutoApprover`, `dispatchApproved`, `decided_by`, `MinApprovers`, root `zoa approve`) is **zero** in product code (tests may reference removals only until updated).

### 9 — POC catalog fields (notes, quorum)

Same as §8 catalog rows: **no** `min_approvers`, **no** `require_decision_note`, **no** approve/reject HTTP body — one **`reviewer`** per row.

### 10 — Force, dry-run, cooldown vs approval

| Phase                     | Catalog peer + **real** run                                                 | Catalog peer + **`--dry-run`**                                                                                                                                                                                                                                                                                                           | Catalog `none`     |
| ------------------------- | --------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------ |
| **Create `run <action>`** | Row `approval=pending`; **no** dispatch; no force/cooldown side effects yet | **Bypass peer wait:** execute safe **`DryRunAction`** immediately (read-only path). Row may still record intent (`approval` policy TBD: e.g. `none` for dry-run-only row or `pending` without blocking dry-run — implementers: prefer **run dry-run without waiting for approve** because catalog declared peer only for mutating path). | Dispatch as today. |
| **Dispatch `run <uuid>`** | Requester-only; force/cooldown from **frozen row**                          | N/A if dry-run already ran at create                                                                                                                                                                                                                                                                                                     | Same               |

**Write TA without `DryRunAction`:** operator passes `--dry-run` → **400** `dry_run_not_supported` (“this action has no dry-run; add `DryRunAction` in catalog or run without `--dry-run`”) — same spirit as today’s `dry_run_misconfigured`.

**Dispatch `run <uuid>` (post-approve):** apply **`--force`**, **cooldown**, params from **frozen row**; CLI cannot change params (Mode B).

### 11 — List / history / environment / metrics

| Topic                           | Decision                                                                                                                                                                                                                                                                                                   |
| ------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **`APPROVAL` column**           | **Default table** on **`zoa breakglass list                                                                                                                                                                                                                                                                | history`** (already) and **`zoa action list | history`** (add column — not wide-only). JSON always includes `approval`. Optional **`REVIEWER`** in wide only. |
| **`ZOA_ENVIRONMENT`**           | **Only:** central SSM deployment records, RC pipeline → Lambda env, human **`zoa deployments`** / **`zoa targets`** first column (like deployment name). **Not** on session/BG/execution Dynamo rows. E2E/terraform **output** `zoa_environment` beside `deployment_name`.                                 |
| **Prometheus approval metrics** | **Separate observability story** — epic 60292 **does not** add approval Pending gauges. **Break-glass `GrantCount`:** keep emitting on request/activate/expire; extend dims to include `approval=none` — **do not** break existing dashboards; coordinate in observability Jira if label semantics change. |

### 12 — Operator docs

**approval-workflow.md** and references are **POC/seed** until epic merges — then **replace** with this proposal’s behavior (not a incremental “migration guide”).

### 13 — Former “open” items — explicit resolution

| Topic                                  | Resolution                                                                                                                                                                                                          |
| -------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Compound id**                        | **No data migration.** Compound **`deployment/<id>`** remains **laptop → Access** routing only (sessions today). **Extend** same pattern to **`zoa action approve                                                   | reject`**, **`zoa breakglass approve | reject`**, and fleet **history** with API filters (`--approval`). Not a store identity field. |
| **CI approval e2e**                    | **`zoa_approval_e2e_operator_uids`** (`seaplane-e2e`); Go fast path on **self** skips all reviewer checks.                                                                                                          |
| **Seaplane tier gates**                | **`config/`** → four **`zoa_approval_enforce_reviewer_*`** in pipeline JSON; same path for self, e2e UIDs, title min levels. See [workflow tier section](approval-workflow.md#policy-by-tier-interim-s3-directory). |
| **Directory S3 access**                | **Resolved in internal** — bucket policy + Lambda **`ZOA_APPROVAL_DIRECTORY_*`** env; **`pkg/approval`** loads JSON at runtime (HTTP cannot override Lambda env).                                                   |
| **Directory JSON schema (v1 minimum)** | **`uid`**, **`manager`** (immediate DN), **`title`** required; **`c`** optional (empty = no country check); **`memberOf`** reserved (v1 manager logic uses **`manager`** chain only).                               |

---

## Open decisions (track in epic)

| #   | Topic                             | Options / notes                                                                                                                                                           |
| --- | --------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | Final JSON schema                 | **Resolved v1** — see [Directory JSON schema](#13-former-open-items--explicit-resolution)                                                                                 |
| 2   | Directory delivery                | Git file in internal + S3 object (v1) vs upload-only                                                                                                                      |
| 3   | SSM handoff (central)             | `/infra/zoa/approval-directory/root_approver_uids` only; bucket coordinates in Terraform                                                                                  |
| 4   | Cross-account S3 read             | **Resolved** — bucket policy in **zoa-approval-directory** module; Lambda IAM in seaplane                                                                                 |
| 5   | `ZOA_APPROVAL_ROOT_APPROVER_UIDS` | Comma-separated; **internal** → central SSM only (interim)                                                                                                                |
| 6   | Snapshot freshness                | Defer / optional (static file)                                                                                                                                            |
| 7   | Go vs OPA                         | **Resolved:** Rego in-repo + thin Go wrapper; cheap gates in Go                                                                                                           |
| 8   | TA second-step command            | **Resolved:** **`zoa action run <execution-uuid>`** (dispatch mode; spec in proposal) — not `--execution-id`                                                              |
| 9   | HTTP route shape                  | **Resolved:** pillar-nested `…/breakglass/requests/{id}/approve\|reject`, `…/trusted-actions/runs/{id}/approve\|reject\|dispatch`                                         |
| 10  | Compound id (`deployment/id`)     | **Resolved** — routing only; extend to pillar approve/reject; **no** migration                                                                                            |
| 11  | Approval CI across envs           | **Resolved** — **`ZOA_APPROVAL_E2E_OPERATOR_UIDS`**; Go fast path on e2e self (skips all reviewer checks)                                                                 |
| 14  | Per-env approval overrides        | **Resolved** — `config/` + pipeline JSON → per-deploy Lambda env; see [Tier gates](#tier-gates-seaplane--lambda-env-for-this-deployment)                                  |
| 12  | Country in v1                     | Schema + evaluator ready; **no** catalog enforcement until compliance defines rules (e.g. US / CA)                                                                        |
| 17  | Multi-approver                    | **Out of scope v1** — single approve/reject only                                                                                                                          |
| 13  | `ZOA_ENVIRONMENT`                 | **`zoa_environment` in config** + Lambda env + SSM; e2e env like `ZOA_DEPLOYMENT_NAME`; ephemeral `ci` → `eph-ci` else `eph-dev`                                          |
| 18  | Root chain enforcement toggle     | **Resolved:** **`ZOA_APPROVAL_ENFORCE_REVIEWER_ROOT_CHAIN`** × catalog `checks.root_chain`; Rego `enforce_reviewer_root_chain`; root UIDs always from SSM when configured |
| 19  | Approve/reject comment            | **None** — empty HTTP body                                                                                                                                                |
| 15  | Worker `dispatchApproved`         | Remove for peer TA; keep poll/GC/reaper                                                                                                                                   |
| 16  | IC central operator login (74932) | Deferred; PR #100 + Jira comment 19738639; not a 60292 dependency                                                                                                         |
| 20  | After approve                     | **Resolved:** `approval=approved`, **`status=pending`** until activate/dispatch; never `status=active`/`dispatched` on approve                                            |
| 21  | Reject terminal `status`          | **Resolved:** `status=rejected` (drop **`denied`**; no migration — pre-production)                                                                                        |
| 22  | Catalog hour fields               | **Resolved:** `request_hours`; BG `grant_hours`; TA `dispatch_hours` (no `default_` prefix)                                                                               |
| 23  | Row deadline fields               | **Resolved:** `request_expires_at`; BG `grant_expires_at`; TA `dispatch_expires_at`                                                                                       |
| 24  | `pkg/approval` internals          | **Resolved:** shared hour→expires helpers; **no `*_ttl` names** in code; pillar picks `grant_expires_at` vs `dispatch_expires_at`                                         |
| 25  | Dispatch vs activate count        | **Resolved:** BG **many** `activate` per request within `grant_expires_at`; TA **one** dispatch per `executionId` within `dispatch_expires_at`                            |
| 26  | CLI `--wait`                      | **Resolved:** BG wait = **approval** only; TA cases 1–3 in [CLI `--wait`](#cli-wait-behavior-explicit)                                                                    |
| 27  | Activate/dispatch without approve | **Resolved:** **409/410** with `approval_pending`, `approval_rejected`, `expired`, `grant_expired` / `dispatch_expired`                                                   |
| 28  | Row value when no workflow        | **Resolved:** **`approval=none`** at create (not empty, not synthetic `approved`)                                                                                         |
| 29  | Fast path vs workflow             | **Resolved:** workflow **only** if catalog `authorization.approval` is a peer object **≠ `none`**; tier never enables workflow alone                                      |

## Summary

We can ship peer approval **before Identity Center** with a **temporary static directory** (manual Git in internal → central S3, **no automation**), **central SSM** feeding **seaplane** Lambda env, and a **swappable directory provider** (`static-s3` today, IdC later). The durable work is **`pkg/approval`** and pillar UX; the S3 bucket is **throwaway infrastructure** once IdC lands. **Cross-account S3 read** from RC/MC Lambdas is the interim infra loop. Full workstream list: [Delivery workstreams](#delivery-workstreams-rosaeng-60292).
