# Break-glass — Execution

How **temporary** Kubernetes and AWS credentials are created, wired into the boundary shell, and torn down after **`zoa breakglass activate`**. Mental model: [architecture.md](architecture.md). TA dispatch counterpart: [trusted-actions/execution.md](../trusted-actions/execution.md).

| Audience       | Read instead                                                                              |
| -------------- | ----------------------------------------------------------------------------------------- |
| Operator       | [Operator guide](README.md), [CLI break-glass](../reference/cli-reference.md#break-glass) |
| Profile author | [authoring.md](authoring.md)                                                              |

**Planes:** Same **API Lambda** (VPC, EKS + STS) as Trusted Actions. Caller is always the **boundary task role** over SigV4. Human **`operator`** comes from the [identity bridge](../platform/identity-bridge.md).

## Lifecycle (request → approve → activate)

Each grant is one **profile** (`name`, credential **scope** kube **or** aws per request). Shipped profiles use catalog **peer** `authorization` — create leaves **`approval=pending`** until a peer approves on Access/API; **`activate`** is always a separate operator step ([approval workflow](../platform/approval-workflow.md)).

```mermaid
sequenceDiagram
    participant B as Boundary (zoa CLI)
    participant API as API Lambda
    participant DDB as Break-glass DynamoDB
    participant Audit as Audit DynamoDB
    participant Laptop as Laptop (optional)

    B->>API: POST /breakglass/{profile}/requests
    API->>DDB: PUT request (pending, approval=pending)
    API->>Audit: breakglass request
    API-->>B: request-id, grant_expires_at

    opt Peer approve (laptop)
        Laptop->>API: POST …/approve (Access Lambda)
        API->>DDB: approval=approved (status stays pending)
    end

    Note over B: Same ECS task as create (task_id match)
    B->>API: POST /breakglass/requests/{id}/activate
    API->>API: Resolve identity (task → operator)
    alt kube scope
        API->>API: EnsureBreakglassKube + TokenRequest
        API-->>B: kube token + cluster metadata
    else aws scope
        API->>API: STS AssumeRole (standing BG role)
        API-->>B: access key + session token
    end
    API->>DDB: append activate_events
    API->>Audit: breakglass activate
    B->>B: Write kubeconfig / aws-credentials, update active symlinks
    Note over B: stock kubectl / aws (not zoa action run)
```

**Activate is not implicit:** `request --wait-approval` and `get --wait-approval` only poll the **approval** column; the operator must run `zoa breakglass activate` explicitly after `approval=approved`.

## Activate flow (kube scope)

Profile metadata `scope: kube` drives RBAC from `pkg/breakglass/` (same RBAC structs as TAs, but **per-request** identity, not per-execution).

```mermaid
sequenceDiagram
    participant B as Boundary CLI
    participant API as API Lambda
    participant EKS as Target EKS
    participant DDB as DynamoDB

    B->>API: POST …/activate (approved grant)
    API->>API: operator match request
    API->>EKS: Ensure namespace zoa-jobs
    API->>EKS: Per-grant kube RBAC (SA + role + binding, see below)
    API->>EKS: TokenRequest (audience, TTL capped ≤1h)
    API->>DDB: append activate_events
    API-->>B: token, server, CA, kube_token_expires_at
    B->>B: kubeconfig under ~/.config/zoa/breakglass/{requestId}/
    B->>B: active → set KUBECONFIG for shell
```

**Kube object names (parallel to TA `zoa-exec-<executionId>`):** one basename per grant — **`zoa-bg-<requestId>`** — names the ServiceAccount in `zoa-jobs`, the ClusterRole, and the ClusterRoleBinding (shipped profiles are cluster-scoped; see `pkg/executor/breakglass_resources.go`). The diagram shortens that to “per-grant kube RBAC” so the sequence stays readable. Labels on every object: `app.kubernetes.io/managed-by=zoa` and `zoa.openshift.io/request-id=<requestId>` (worker orphan GC uses the request-id selector).

The API Lambda **control-plane client** creates those resources; the boundary task role does **not** need permission to create cluster RBAC or to call `AssumeRole` for break-glass AWS roles.

## Activate flow (aws scope)

AWS break-glass profiles (`aws_read`, `aws_write`, `aws_elevated`) select a **pre-provisioned** IAM role via profile **`name`** → `BREAKGLASS_AWS_*_ROLE_ARN` (Terraform `breakglass_iam.tf` in **rosa-seaplane**). The Lambda execution role may `sts:AssumeRole` only into those roles.

```mermaid
sequenceDiagram
    participant B as Boundary CLI
    participant API as API Lambda
    participant STS as AWS STS
    participant DDB as DynamoDB

    B->>API: POST …/activate (approved grant)
    API->>API: operator match request
    API->>STS: AssumeRole(role_arn, RoleSessionName=zoa-bg-{requestId})
    Note over STS: Duration min 15m, max 1h, capped by grant remaining
    API->>DDB: append activate_events
    API-->>B: access_key_id, secret, session_token, expiration, region
    B->>B: ~/.config/zoa/breakglass/aws-credentials [default]
    B->>B: active → set AWS_SHARED_CREDENTIALS_FILE
```

**CloudTrail:** management events attribute the session to `zoa-bg-<request-id>` via `RoleSessionName` (`pkg/executor/breakglass_aws.go`).

## What gets created

Break-glass favors **interactive** stock CLIs over a single Lambda TA execution.

### Kube scope

| Artifact           | Name / location                                   | Lifetime                                  |
| ------------------ | ------------------------------------------------- | ----------------------------------------- |
| ServiceAccount     | `zoa-jobs/zoa-bg-<requestId>`                     | Until worker GC after grant expiry        |
| ClusterRole        | `zoa-bg-<requestId>` (rules from profile RBAC)    | Same — **same basename** as the SA        |
| ClusterRoleBinding | `zoa-bg-<requestId>` → binds SA to ClusterRole    | Same                                      |
| Bearer token       | TokenRequest; not a long-lived Secret             | ≤ **1h** (also capped by grant time left) |
| Boundary files     | `~/.config/zoa/breakglass/<requestId>/kubeconfig` | Operator disk in boundary home            |
| Shell env          | `KUBECONFIG` via `active` + `PROMPT_COMMAND`      | While grant active and file present       |

**Kubernetes audit:** `user.username` is `system:serviceaccount:zoa-jobs:zoa-bg-<requestId>` — filter EKS audit logs on that SA name to correlate with the grant id.

Code path: `EnsureBreakglassKube` → `createBreakglassResourcesIdempotent` (`pkg/executor/breakglass_resources.go`), token issue (`pkg/executor/breakglass_kube.go`), HTTP handler `handleBreakglassRequestActivate` (`pkg/api/breakglass_request.go`).

### Aws scope

| Artifact       | Name / location                                                 | Lifetime                                           |
| -------------- | --------------------------------------------------------------- | -------------------------------------------------- |
| IAM session    | Assumed role from `BREAKGLASS_AWS_*_ROLE_ARN` env on API Lambda | **15m–1h** STS session                             |
| Session name   | `zoa-bg-<requestId>`                                            | Appears in CloudTrail `Username` / session context |
| Boundary files | `~/.config/zoa/breakglass/aws-credentials` (`[default]`)        | Rewritten on each aws scope activate               |
| Shell env      | `AWS_SHARED_CREDENTIALS_FILE` when aws grant active             | No `AWS_PROFILE`                                   |

No S3 job, no async runner, and no per-activation K8s Job — credentials return in the **activate HTTP response** and are written locally by the CLI (`internal/cli/breakglass_activate.go`).

## Three clocks (request, grant, credential)

| Clock           | Source                                                        | Effect                                                                                                             |
| --------------- | ------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| **Request TTL** | Profile `default_request_hours` → `request_expires_at`        | Pending request expires without decision                                                                           |
| **Grant**       | Profile `default_grant_hours` at approve → `grant_expires_at` | After timestamp passes, `activate` returns gone; worker later sets `status=expired` for list/GC                    |
| **Credential**  | `pkg/breakglass/credential.go` max + `min(grant left, max)`   | `kubectl` / `aws` stop when creds expire **even if grant still valid**; **409** if grant left is below API minimum |

Operators see grant + cred in PS1 (`grant~…`, `cred~…`); `active` stores `credentialExpiresAt`. Operator summary: [README — Two clocks](README.md#two-clocks-grant-vs-credentials). Profile TTL defaults: metadata `default_grant_hours` / `default_request_hours` in `pkg/breakglass/`.

**Refresh:** `zoa breakglass activate <same-request-id>` again from any boundary session while `status=active`, `approval=approved`, and before `grant_expires_at`. Re-activate replaces tokens and STS keys; it does not create a new request.

## Boundary shell wiring

Break-glass credentials are **deliberately separate** from the ECS task role used by `zoa` for TAs.

| Tool      | Credential source                                                                                     |
| --------- | ----------------------------------------------------------------------------------------------------- |
| `kubectl` | `KUBECONFIG` → active kube break-glass kubeconfig                                                     |
| `aws`     | `AWS_SHARED_CREDENTIALS_FILE` → break-glass file when an aws grant is active; unset without aws grant |
| `zoa`     | Task role only (Lambda / TA plane); **ignores** break-glass files                                     |

At most one active **kube** and one active **aws** grant are tracked in `~/.config/zoa/breakglass/active` (written by `internal/cli/breakglassactivegrants` on `zoa breakglass activate`). The boundary image `PROMPT_COMMAND` reads that JSON and applies `KUBECONFIG` / `AWS_SHARED_CREDENTIALS_FILE` so operators do not hand-export keys.

## Audit and attribution

| Store                         | What to search                                                           |
| ----------------------------- | ------------------------------------------------------------------------ |
| ZOA audit / break-glass table | `request_id`, `operator`, `scope`, `activate_events` (at, task, session) |
| EKS audit                     | `user.username` ~ `zoa-bg-<requestId>`                                   |
| CloudTrail                    | Session / user name `zoa-bg-<requestId>` for assumed-role API calls      |

The apiserver never sees the human username; attribution chains **boundary task** → identity bridge → **request row** → **SA or STS session name**.

**Data-plane forensics:** copy-paste CloudTrail and CloudWatch Logs Insights recipes keyed on `zoa-bg-<request-id>` → [evidence.md](evidence.md).

## Contrast with Trusted Actions

| Dimension    | Trusted Action                                 | Break-glass                                                           |
| ------------ | ---------------------------------------------- | --------------------------------------------------------------------- |
| Entry        | `zoa action run <action>`                      | `zoa breakglass activate` then stock CLI                              |
| K8s identity | `zoa-exec-<executionId>` per run               | `zoa-bg-<requestId>` per grant                                        |
| AWS identity | Shared read/write TA roles per TA              | Standing BG roles + `zoa-bg-<requestId>` session                      |
| Execution    | Sync impersonation or async Job + `zoa-runner` | No executor `Execute()`; operator drives tools                        |
| Output       | S3 `output.json` + logs                        | Command stdout/stderr in boundary; platform logs only                 |
| Cleanup      | End of TA / Job / GC labels                    | Grant expiry + `CleanupBreakglass` (`pkg/scheduler/breakglass_gc.go`) |
| Approval     | TA metadata + workflow                         | Scope `authorization` + same approve HTTP pattern                     |

For TA execution flows, see [trusted-actions/execution.md](../trusted-actions/execution.md).

## Expiry and cleanup

Worker hygiene runs on **`reconciler`** and **`gc`** ticks (`expireApprovalBreakglass`, `garbageCollectBreakglass`, `orphanGCBreakglass` on `Reconciler` — see [Worker routes](../platform/worker-routes.md); `BreakglassStore` wired in `NewReconciler` from `cmd/zoa-lambda/main.go`). Not a separate EventBridge schedule:

1. **TTL already passed** on pending rows → worker sets `status=expired` (matches `request_expires_at`; activate was already impossible if clock-driven rules applied)
2. **TTL already passed** on active grants → worker sets `status=expired` (`approval` unchanged); activate already returned `grant_expired` after `grant_expires_at`
3. For expired kube grants → `CleanupBreakglass` deletes `zoa-bg-<requestId>` SA/RBAC in `zoa-jobs`

STS sessions and kube tokens become invalid at their own TTL; GC is **RBAC hygiene** on the cluster.

## Infrastructure and configuration

| Concern                                                              | Where                                                                                                                                             |
| -------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------- |
| Break-glass DynamoDB table                                           | Terraform **rosa-seaplane** (`zoa` module); **`BREAKGLASS_TABLE` required** on Access, API, Worker (same as `EXECUTION_TABLE` / `SESSIONS_TABLE`) |
| Standing AWS BG roles + trust                                        | `terraform/modules/zoa-lambda/breakglass_iam.tf`                                                                                                  |
| API env: `BREAKGLASS_AWS_READ_ROLE_ARN`, `…_WRITE_…`, `…_ELEVATED_…` | Rendered per region/target                                                                                                                        |

Executor env mirrors TA EKS settings (`EKS_CLUSTER_*`, `ZOA_JOBS_NAMESPACE`) because the same API Lambda client mutates the cluster.

## Package map (quick)

| Package                                | Role                                                                    |
| -------------------------------------- | ----------------------------------------------------------------------- |
| `pkg/breakglass/`                      | Profile catalog (scope kube\|aws, RBAC or IAM composition, TTL)         |
| `pkg/api/breakglass_request.go`        | HTTP: request create/get/list, activate                                 |
| `pkg/executor/breakglass_*.go`         | Kube RBAC + token, STS assume                                           |
| `pkg/store/`                           | Break-glass request persistence                                         |
| `internal/cli/breakglassactivegrants/` | Go side of `active` + credential paths (shell prompt consumes `active`) |
| `internal/cli/breakglass*.go`          | Operator commands and activate artifact writes                          |
