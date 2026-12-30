# Lambda — Implementation (code map)

Contributor map for the **`zoa-lambda`** binary across **Access**, **API**, and **Worker**. High-level topology: [Lambda model](lambda-model.md). Pillar-specific execution flows:

- [Boundary execution](../boundary/execution.md) — sessions (Access)
- [Trusted Actions execution](../trusted-actions/execution.md) — `zoa action run`
- [Break-glass execution](../break-glass/execution.md) — grants and activate

**Planes:** **Access** (laptop → sessions, RC, no VPC) and **API/Worker** (per-VPC) share one image (`HANDLER_MODE`). Production dispatch is from inside the **boundary** container. End-to-end operator sequence: [Operator workflow §4](../guides/operator-workflow.md#4-start-session-join-exec-and-ownership).

## Response streaming

Standard Lambda response body is limited to 6MB. Native Go streaming (`LambdaFunctionURLStreamingResponse` from `aws-lambda-go`) with `RESPONSE_STREAM` invoke mode on the Function URL enables streamed responses up to 200MB (first 6MB uncapped, remainder at 2MBps). This limit applies equally to sync TA outputs (returned inline) and async outputs (proxied from S3 via `zoa action download`) — both are served through the API Lambda response. The streaming adapter lives in `pkg/lambdahttp/` and converts Function URL events to `net/http` requests served by the standard Go handler.

## Package responsibilities

### `pkg/actions` — Trusted Action registry

Defines the `Action` interface (`Metadata`, `Validate`, `Execute`) and a global in-memory registry. Authoring: [trusted-actions/authoring.md](../trusted-actions/authoring.md).

### `pkg/breakglass` — Break-glass profile registry

Profile catalog (scope, RBAC, TTL, approval). Authoring: [break-glass/authoring.md](../break-glass/authoring.md).

### `pkg/lambdahttp` — Function URL streaming adapter

Converts AWS Lambda Function URL events into standard `*http.Request` objects. Injects SigV4 **`userArn`** from `requestContext.authorizer.iam` into request context (`AuthenticatedCallerARN`).

### `pkg/metrics` — CloudWatch EMF instrumentation

HTTP and execution metrics from `pkg/api/router.go`. See [observability.md](observability.md).

### `pkg/api` — HTTP handlers

- **`router.go`** — API mode route registration; pillar handlers in `action_*.go` and `breakglass_*.go`.
- **`action_run.go` / `action_catalog.go` / `action_execution.go` / `action_artifact.go`** — Trusted Action catalog, dispatch (`handleActionRun`), runs, artifacts.
- **`breakglass_catalog.go` / `breakglass_request.go` / `breakglass_workflow.go` / `breakglass_service.go`** — Break-glass catalog and request lifecycle on the same router.
- **`access.go` / `access_breakglass.go`** — Access mode: sessions, targets, laptop approve/reject.

### `pkg/handler` — Lambda event router

`HANDLER_MODE` = `api`, `worker`, or `access`. Routes HTTP (api/access) or worker schedules `reconciler`, `gc`, `reaper`.

### `pkg/executor` — Execution engine

TA sync/async impersonation and break-glass activate paths. TA steps: [trusted-actions/execution.md](../trusted-actions/execution.md). Break-glass: `breakglass_*.go`.

### `pkg/scheduler` — Scheduled work

[Worker routes](worker-routes.md) — reconciler, GC, session reaper, break-glass hygiene.

### `pkg/store` — DynamoDB persistence

[Storage](storage.md) — executions, audit, sessions, break-glass.

### `pkg/config` — Environment configuration

Terraform-managed env vars (representative subset):

| Env Var                          | Default    | Mode                | Description                           |
| -------------------------------- | ---------- | ------------------- | ------------------------------------- |
| `HANDLER_MODE`                   | —          | all                 | `api`, `worker`, or `access`          |
| `EXECUTION_TABLE`                | —          | api, worker         | DynamoDB executions table             |
| `AUDIT_TABLE`                    | —          | api, access         | DynamoDB audit table                  |
| `SESSIONS_TABLE`                 | —          | api, worker, access | Boundary sessions (bridge + reaper)   |
| `BREAKGLASS_TABLE`               | —          | api, worker, access | Break-glass grants                    |
| `TARGETS_SSM_PREFIX`             | —          | access              | SSM prefix for `/zoa/targets/...`     |
| `SESSION_IDLE_TIMEOUT_SECONDS`   | 3600       | worker              | Boundary idle reaper                  |
| `SESSION_STALE_CREATING_SECONDS` | 900        | worker              | Stale **`creating`** reaper           |
| `SESSION_MAX_DURATION_HOURS`     | 4          | access              | Default session deadline at start     |
| `ARTIFACT_BUCKET`                | —          | both                | S3 bucket for TA output/logs          |
| `TARGET_CLUSTER`                 | —          | both                | Target EKS cluster identifier         |
| `ZOA_TARGET_TYPE`                | —          | api, worker         | `rc` or `mc` — registry filter        |
| `EXECUTION_DEADLINE_SECONDS`     | 295        | both                | Code deadline for sync TA             |
| `RECONCILER_DEADLINE_SECONDS`    | 55         | worker              | Scheduled route deadline              |
| `MAX_BATCH_PER_TICK`             | 30         | worker              | Items per scheduled phase             |
| `WRITE_COOLDOWN_SECONDS`         | 300        | api                 | Default write cooldown                |
| `MAX_CONCURRENT_PER_TARGET`      | 10         | api                 | Max active executions per target      |
| `ZOA_JOBS_NAMESPACE`             | `zoa-jobs` | both                | K8s namespace for execution resources |

## Safety controls

| Control               | Mechanism                                                                                                 |
| --------------------- | --------------------------------------------------------------------------------------------------------- |
| Write cooldown        | DynamoDB query for recent same-action on target                                                           |
| Max concurrent        | Count active executions per target                                                                        |
| HCP namespace block   | `get_secret` rejects `cluster-*` namespaces. `get_hosted_kubeconfig` reads one admin kubeconfig on an MC. |
| Owner reference check | `delete_pod` refuses standalone pods                                                                      |
| Timeout ceiling       | Per-TA timeout bounded by env deadlines                                                                   |
| Batch limit           | Scheduled phases cap at `MAX_BATCH_PER_TICK`                                                              |
