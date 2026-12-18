# Trusted Actions — Execution

How **`zoa action run`** dispatches through the API Lambda: sync, async, and planned manual approval. Human **`operator`** on executions and audit comes from the [identity bridge](../platform/identity-bridge.md). Package map and Worker scheduling: [implementation](../platform/implementation.md), [worker routes](../platform/worker-routes.md).

## Execution flow (sync)

The diagram below is the **API Lambda TA path** (SigV4). The designed caller is the **boundary task role**. Which principals may invoke the URL is set in Function URL IAM policy (Terraform) — see [Invoke access vs audit attribution](../platform/identity-bridge.md#invoke-access-vs-audit-attribution).

```mermaid
sequenceDiagram
    participant CLI as Caller (SigV4)
    participant API as API Lambda
    participant EKS as Target EKS
    participant DDB as DynamoDB
    participant S3 as S3

    CLI->>API: POST /run
    API->>API: 1. Validate action + params
    API->>API: 2. Check cooldown/concurrency
    API->>DDB: 3. PUT execution (dispatched)
    API->>DDB: 4. PUT audit entry
    API->>EKS: 5. Create SA + Role + RoleBinding
    API->>EKS: 6. Execute TA (impersonate SA)
    API->>S3: 7. Upload output.json + logs
    API->>EKS: 8. Cleanup SA + RBAC
    API->>DDB: 9. UPDATE status (succeeded/failed)
    API-->>CLI: Return {id, status, mode}
```

## Execution flow (async)

```mermaid
sequenceDiagram
    participant CLI as CLI (SigV4)
    participant API as API Lambda
    participant DDB as DynamoDB
    participant EKS as Target EKS
    participant Worker as Worker Lambda
    participant S3 as S3

    CLI->>API: POST /run (async)
    API->>API: 1. Validate action + params
    API->>DDB: 2. PUT execution (dispatched)
    API->>DDB: 3. PUT audit entry
    API->>EKS: 4. Create SA + RBAC + STS Secret + Job
    API-->>CLI: Return {id, "dispatched"}

    Note over Worker,EKS: EventBridge triggers Worker every 1m
    Worker->>DDB: Query dispatched executions
    Worker->>EKS: Check Job status
    Note over Worker: No action (Job still running)

    Note over EKS,S3: Job completes
    EKS->>S3: zoa-runner uploads output + logs
    Worker->>DDB: Query dispatched executions
    Worker->>EKS: Detect Job completion
    Worker->>DDB: UPDATE status (succeeded)
    Worker->>EKS: Cleanup SA + RBAC + Job
```

## Execution flow (manual approval · PLANNED)

```mermaid
sequenceDiagram
    participant CLI as CLI (SigV4)
    participant API as API Lambda
    participant DDB as DynamoDB
    participant Approver as Approver (CLI)
    participant Reconciler as Worker Lambda<br/>(scheduled)
    participant Executor as Worker Lambda<br/>(new invocation)
    participant EKS as Target EKS
    participant S3 as S3

    CLI->>API: POST /run (requires approval)
    API->>DDB: PUT execution (pending)
    API->>DDB: PUT audit entry
    API-->>CLI: Return {id, "pending"}

    Note over Approver,DDB: Approver reviews and approves
    Approver->>API: POST /approve/{id}
    API->>DDB: UPDATE status (approved)
    API-->>Approver: Return {id, "approved"}

    Note over Reconciler: EventBridge triggers (every 1m)
    Reconciler->>DDB: Query approved executions
    Reconciler->>DDB: UPDATE status (dispatched)
    Reconciler->>Executor: Self-invoke (InvocationType=Event)

    alt Sync execution
        Executor->>EKS: Create SA + RBAC
        Executor->>EKS: Execute TA (impersonate SA)
        Executor->>S3: Upload output + logs
        Executor->>EKS: Cleanup SA + RBAC
        Executor->>DDB: UPDATE status (succeeded)
    else Async execution
        Executor->>EKS: Create SA + RBAC + STS Secret + Job
        Note over Reconciler,EKS: Future ticks monitor Job status
        Reconciler->>EKS: Check Job status (every 1m)
        Reconciler->>DDB: UPDATE status (succeeded/failed)
        Reconciler->>EKS: Cleanup SA + RBAC + Job
    end
```

## What gets created

**Sync** — ephemeral K8s resources created and destroyed within a single Lambda invocation:

- ServiceAccount + Role + RoleBinding (scoped RBAC from TA metadata)
- TA executes via SA impersonation (K8s audit logs show only the declared RBAC)
- Output uploaded to S3, status updated in DynamoDB, all resources cleaned up before responding

**Async** — a K8s Job with separated execution and upload permissions:

- ServiceAccount + Role + RoleBinding (K8s RBAC for TA execution only)
- STS Secret with scoped session credentials (S3 upload only, restricted to execution prefix via session policy)
- Job runs `zoa-runner` which executes the TA and uploads output to S3
- No output size limit — writes directly to S3 without Lambda response constraints
- Clean permission separation: SA in K8s audit logs has only TA-declared RBAC; S3 upload uses a separate STS credential with no K8s permissions

## Contrast with break-glass

| Dimension    | Trusted Action (`zoa action run`) | Break-glass                            |
| ------------ | --------------------------------- | -------------------------------------- |
| K8s identity | `zoa-exec-<executionId>` / run    | `zoa-bg-<requestId>` / grant           |
| Operator UX  | Output in PTY or `zoa action get` | Stock `kubectl` / `aws` after activate |

Full break-glass execution model: [break-glass/execution.md](../break-glass/execution.md).

## Related

- [Architecture](architecture.md) — registry, scopes, modes
- [Authoring](authoring.md) — new actions in `pkg/actions/`
- [Timeout tuning](timeout-tuning.md) — deadlines and limits
- [Approval workflow](../platform/approval-workflow.md)
