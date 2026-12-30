# Trusted Actions — Execution

How **`zoa action run`** dispatches through the API Lambda: sync, async, and **peer approval** (create → approve → dispatch by UUID). Human **`operator`** on executions and audit comes from the [identity bridge](../platform/identity-bridge.md). Package map and Worker scheduling: [implementation](../platform/implementation.md), [worker routes](../platform/worker-routes.md).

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

## Execution flow (peer approval)

Catalog peer objects (`authorization.approval` with `checks`) use **create → approve → dispatch**:

1. **Create** — `zoa action run <action>` on API: row with `approval=pending`, lifecycle **`status=pending`**, `request_expires_at`; response `approval_required` (no dispatch).
2. **Approve** — peer `zoa action approve …` on Access/API: `approval=approved`, `dispatch_expires_at` set; **`status` stays `pending`**.
3. **Dispatch** — same operator `zoa action run <execution-uuid>` on API: transition to `dispatched`, then same sync/async path as `approval: none` (API runs sync or creates Job; Worker **polls** async Jobs only).
4. **Expire** — if request or dispatch windows end without step 2 or 3, Worker **`expireApprovalExecutions`** sets **`status=expired`** (reconciler 1m + GC 5m). The Worker does **not** auto-dispatch after approve.

Full clocks, Rego, and CLI: [approval workflow](../platform/approval-workflow.md). Worker phase list: [worker routes](../platform/worker-routes.md).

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
