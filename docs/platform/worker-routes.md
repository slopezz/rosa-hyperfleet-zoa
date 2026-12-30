# ZOA Worker — routes and scheduled phases

The **Worker Lambda** (`HANDLER_MODE=worker`, one per target VPC: RC and each MC) handles **Trusted Actions** lifecycle hygiene (poll, timeout, **peer-window expiry**, GC), **break-glass** grant expiry and kube cleanup, and **boundary session** enforcement. It does **not** serve HTTP and does **not** run TA actions — **API** dispatches sync/async work and **Access** runs laptop session flows.

Implementation entry: `pkg/handler/handler.go` → `pkg/scheduler/`. Terraform schedules: `terraform/modules/zoa-lambda/main.tf` in [rosa-seaplane](https://github.com/openshift-online/rosa-seaplane).

See also [Lambda model](lambda-model.md), [approval workflow](approval-workflow.md), [session reaper](../boundary/session-reaper.md), [break-glass execution](../break-glass/execution.md).

## How an invocation is routed

| Event payload            | Handler                                     | Primary type     |
| ------------------------ | ------------------------------------------- | ---------------- |
| `{"route":"reconciler"}` | `handleScheduledEvent` → `Reconciler.Run`   | EventBridge ~1 m |
| `{"route":"gc"}`         | `handleScheduledEvent` → `Reconciler.RunGC` | EventBridge ~5 m |
| `{"route":"reaper"}`     | `handleScheduledEvent` → `Reaper.Run`       | EventBridge ~5 m |

Scheduled routes use `RECONCILER_DEADLINE_SECONDS` (default 55s).

Each route is a **separate Lambda invocation** (not a chain inside one run). Multiple schedules can overlap; they share the worker reserved concurrency pool.

```mermaid
flowchart TB
  subgraph worker["Worker Lambda per VPC"]
    H[handler.HandleEvent]
    H --> R[route reconciler → Reconciler.Run]
    H --> G[route gc → Reconciler.RunGC]
    H --> P[route reaper → Reaper.Run]
  end
  EB1[Scheduler 1m] --> R
  EB5a[Scheduler 5m gc] --> G
  EB5b[Scheduler 5m reaper] --> P
```

Unknown `route` values return an error from `handleScheduledEvent`.

## Route: `reconciler` (1 minute)

`Reconciler.Run` — TA hot path (poll, timeout, expire), TA GC, then break-glass hygiene.

| Step | Method (`*Reconciler`)       | Pillar | `phase` (logs)                   | What it does                                                                                                                                                                           |
| ---- | ---------------------------- | ------ | -------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1    | `pollAsyncJobs`              | TA     | `poll_async_jobs`                | GSI `target-status-index` → `status=dispatched`, `executionMode=async`: read Job `zoa-<executionId>`; transition to `succeeded`/`failed`.                                              |
| 2    | `timeoutDispatched`          | TA     | `timeout_dispatched`             | `dispatched` past execution timeout (+ async overhead) → `timed_out`; delete async Job if present.                                                                                     |
| 3    | `expireApprovalExecutions`   | TA     | `expire_approval`                | GSI → `status=pending`: if `approval=pending` and past **`request_expires_at`**, or `approval=approved` and past **`dispatch_expires_at`**, → `status=expired`. Does **not** dispatch. |
| 4    | `garbageCollect`             | TA     | `garbage_collect`                | Terminal executions past GC delay → `CleanupExecution`; `MarkCleaned` on row.                                                                                                          |
| 5    | `orphanGC`                   | TA     | `orphan_gc`                      | Jobs `app.kubernetes.io/managed-by=zoa` with no execution row and age > 30m → cleanup.                                                                                                 |
| 6    | `cleanupStaleMustGatherPods` | TA     | `cleanup_stale_must_gather_pods` | Terminal must-gather pods (label `zoa.openshift.io/component=must-gather`), age > 30m.                                                                                                 |
| 7    | `expireApprovalBreakglass`   | BG     | `expire_approval`                | GSI → `status=pending`/`active`: past **`request_expires_at`** / **`grant_expires_at`** → `status=expired`, set `expired_at`.                                                          |
| 8    | `garbageCollectBreakglass`   | BG     | `garbage_collect`                | `expired`, `cleaned=false` → `CleanupBreakglass(requestId)`; `MarkCleaned`.                                                                                                            |
| 9    | `orphanGCBreakglass`         | BG     | `orphan_gc`                      | SAs `managed-by=zoa` + `request-id`: Dynamo missing or not pending/active → cleanup.                                                                                                   |

Phase errors increment `phaseErrors` and are logged as `worker phase failed` with `pillar` (`ta`, `breakglass`) and `phase`; later phases still run (unless panic or context cancelled). `MAX_BATCH_PER_TICK` limits several TA loops.

**Peer TA dispatch** is **not** automatic: after `approval=approved`, only the **requesting operator** runs **`zoa action run <execution-uuid>`** on the API (CLI from boundary). The Worker never enqueues or runs that step. See [approval workflow](approval-workflow.md).

**Break-glass note:** approve, activate, and credentials are **API** paths. Worker BG steps are **lifecycle + kube hygiene** only.

## Route: `gc` (5 minutes)

`Reconciler.RunGC` — catch-up when the 1m tick did not finish (batch limits, load). **No** poll or timeout.

| Step | Method                       | Pillar |
| ---- | ---------------------------- | ------ |
| 1    | `expireApprovalExecutions`   | TA     |
| 2    | `garbageCollect`             | TA     |
| 3    | `orphanGC`                   | TA     |
| 4    | `cleanupStaleMustGatherPods` | TA     |
| 5    | `expireApprovalBreakglass`   | BG     |
| 6    | `garbageCollectBreakglass`   | BG     |
| 7    | `orphanGCBreakglass`         | BG     |

Same TA/BG functions as reconciler steps 3–9 (expire + cleanup).

## Route: `reaper` (5 minutes)

`Reaper.Run` — **boundary sessions** only (ECS boundary tasks + DynamoDB `SESSIONS_TABLE`). Not TA or break-glass.

Uses `SESSIONS_TABLE` (required on worker, same as `EXECUTION_TABLE` / `BREAKGLASS_TABLE`). Scoped to `TARGET_CLUSTER` for this deployment.

| Step | Method             | `phase` (logs)   | What it does                                                                                                                              |
| ---- | ------------------ | ---------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| 1    | `runDeadline`      | `deadline`       | GSI `target-status-index`: sessions past `deadline` (`creating` or `active`) → `ecs:StopTask`, `status=terminated`, `deadlineReaperStop`. |
| 2    | `runStaleCreating` | `stale_creating` | `creating` rows older than `SESSION_STALE_CREATING_SECONDS` → stop + terminate.                                                           |
| 3    | `runIdle`          | `idle`           | `active` with `taskId`: SSM + CloudWatch activity; idle longer than `SESSION_IDLE_TIMEOUT_SECONDS` → stop + `idleReaperStop`.             |

Same phase-error pattern as the reconciler (see [session reaper](../boundary/session-reaper.md)).

## TA execution placement

| Mode     | Who runs the action                                                          |
| -------- | ---------------------------------------------------------------------------- |
| Sync TA  | **API Lambda** (`ExecuteSync` in the HTTP request), including peer dispatch. |
| Async TA | **API Lambda** (`DispatchAsync` → Job); reconciler **`pollAsyncJobs`** only. |

## DynamoDB and labels cheat sheet

| Pillar        | Table / index                                                | Worker GSI usage (executions / break-glass)                                           |
| ------------- | ------------------------------------------------------------ | ------------------------------------------------------------------------------------- |
| TA executions | `EXECUTION_TABLE`, GSI `target-status-index`                 | `dispatched` — poll/timeout; `pending` — expire peer/dispatch windows; terminal — GC. |
| Break-glass   | `BREAKGLASS_TABLE`, GSI `target-status-index`                | `pending`/`active` — expire; `expired` — kube GC.                                     |
| Sessions      | `SESSIONS_TABLE`, GSI `target-status-index`, `task-id-index` | Reaper only (ECS + sessions table).                                                   |

K8s identity for TA GC: **Names** `zoa-exec-<executionId>`; async Job `zoa-<executionId>`. Labels `app.kubernetes.io/managed-by=zoa`, `zoa.openshift.io/execution-id`. Break-glass: `zoa-bg-<requestId>`.

## What runs where (operator mental model)

| Operator action                                       | Lambda                                                                                       | Worker                                                                       |
| ----------------------------------------------------- | -------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------- |
| `zoa action run` sync (`approval: none`)              | API (`ExecuteSync` in-request)                                                               | `pollAsyncJobs` / GC / **expire** on reconciler+GC only                      |
| `zoa action run` async (`approval: none`)             | API (`DispatchAsync` → Job)                                                                  | `pollAsyncJobs`, timeout, GC, **expire**                                     |
| TA peer: create → approve → **operator `run <uuid>`** | API create + approve (Access/API); **dispatch only when operator calls `run <uuid>`** on API | **`expireApprovalExecutions`** if windows end without human dispatch         |
| `zoa breakglass request` / `activate`                 | API                                                                                          | `expireApprovalBreakglass`, `garbageCollectBreakglass`, `orphanGCBreakglass` |
| `zoa session start`                                   | Access                                                                                       | `reaper`                                                                     |

## Code map

| File                                 | Contents                                                                                         |
| ------------------------------------ | ------------------------------------------------------------------------------------------------ |
| `pkg/scheduler/reconciler.go`        | `Run`, `pollAsyncJobs`, `timeoutDispatched`                                                      |
| `pkg/scheduler/expire_clock.go`      | Shared RFC3339 cutoff helpers for approval-window expiry                                         |
| `pkg/scheduler/execution_expire.go`  | `expireApprovalExecutions`, `expireApprovalExecutionIfNeeded`, `approvalWindowCutoffExecution`   |
| `pkg/scheduler/breakglass_expire.go` | `expireApprovalBreakglass`, `expireApprovalBreakglassIfNeeded`, `approvalWindowCutoffBreakglass` |
| `pkg/scheduler/gc.go`                | `RunGC`, TA `garbageCollect`, `orphanGC`, `cleanupStaleMustGatherPods`                           |
| `pkg/scheduler/breakglass_gc.go`     | `garbageCollectBreakglass`, `orphanGCBreakglass`                                                 |
| `pkg/scheduler/reaper.go`            | `Reaper.Run`, deadline / stale / idle                                                            |
| `pkg/handler/handler.go`             | `handleScheduledEvent` (worker routes only)                                                      |
| `cmd/zoa-lambda/main.go`             | Wire stores, executor, `NewReaper` (worker)                                                      |
