# API Reference

ZOA exposes its APIs through **two Lambda Function URLs**, each serving a different operational plane:

| Lambda     | `HANDLER_MODE` | Caller                                | Purpose                                                                        |
| ---------- | -------------- | ------------------------------------- | ------------------------------------------------------------------------------ |
| **Access** | `access`       | SRE laptop (via SSM autodiscovery)    | Session lifecycle, targets; break-glass approve/reject (`{deployment}/{id}`)   |
| **API**    | `api`          | Boundary task (`ZOA_API_URL` env var) | Trusted Actions, break-glass, runs, audit; break-glass approve/reject (`{id}`) |

Both share the same `/api/v0` prefix, error envelope, and authentication model. Health and version endpoints are available on both.

## Authentication

All requests must be signed with AWS SigV4. Both Lambda Function URLs use `authorization_type = "AWS_IAM"`.

Identity comes from the **IAM authorizer** on each Function URL (`requestContext.authorizer.iam.userArn`). The **`zoa` CLI** does **not** send operator identity in headers; AWS binds the authenticated principal to the request inside Lambda.

- **Access Lambda** — invoker assumed-role ARN (SRE laptop). Session name on that ARN is the **`operator`** id; used for session ownership.
- **API Lambda** — boundary **ECS task role** ARN (session name = ECS task id). `ResolveIdentity` looks up **`task_id`** in **`boundary-sessions`** when the caller matches the target’s boundary task role name; see [Identity bridge](../platform/identity-bridge.md). Other SigV4 principals are attributed from the session name on their ARN if IAM policy allows them to invoke the URL.

Caller **AWS account id** for audit and DynamoDB keys comes from the same authorizer (`accountId`, or parsed from `userArn`). There are **no** custom identity headers (`X-Operator`, `X-Account-ID`, etc.). JSON requests use `Content-Type: application/json` only.

See [Operator workflow — Identity and SigV4](guides/operator-workflow.md#identity-and-sigv4).

## Base URLs

**Access Lambda** (session plane — SRE laptop):

```
https://<access-function-url-id>.lambda-url.<region>.on.aws
```

The CLI autodiscovers this from SSM (`/zoa/deployments/<deployment>`) when you run `zoa session` or `zoa targets` with a deployment argument. Operators never set this URL manually.

**API Lambda** (TA execution plane — boundary task):

```
https://<api-function-url-id>.lambda-url.<region>.on.aws
```

Each target VPC (RC or MC) has its own API Lambda. Inside the boundary, `ZOA_API_URL` is pre-set by the task definition. Operators never set this URL manually either.

---

# Access Lambda — Session Plane

Served by the Access Lambda (`HANDLER_MODE=access`) in the RC account (no VPC attachment).

## Endpoints

### Health & Version

| Method | Path       | Description                                     |
| ------ | ---------- | ----------------------------------------------- |
| `GET`  | `/health`  | Health check (200 OK)                           |
| `GET`  | `/version` | Server version, commit, build time, mode=access |

### Targets

| Method | Path              | Description                               |
| ------ | ----------------- | ----------------------------------------- |
| `GET`  | `/api/v0/targets` | List targets (RC + MC) for the deployment |

`GET /targets` is not written to the audit trail (read-only discovery, same class as `zoa action catalog` / `zoa action describe` on the API Lambda).

### Sessions

| Method | Path                                  | Description                                                                                |
| ------ | ------------------------------------- | ------------------------------------------------------------------------------------------ |
| `POST` | `/api/v0/sessions/start`              | Start a boundary session                                                                   |
| `GET`  | `/api/v0/sessions`                    | List sessions (filters: `mine`, `status`, `operator`, `target`, `since`, `until`, `limit`) |
| `POST` | `/api/v0/sessions/terminate/{id}`     | Terminate a session (stops ECS task if running)                                            |
| `POST` | `/api/v0/sessions/join/{id}`          | Join a session (provisions boundary task if needed, returns ECS Exec credentials)          |
| `POST` | `/api/v0/sessions/exec-attached/{id}` | Record ECS Exec session attachment (called by CLI after `session-manager-plugin` connects) |

### Peer approve / reject (break-glass)

The same **`POST /api/v0/approve/{id}`** and **`reject/{id}`** routes exist on **Access** (laptop) and **API** (boundary). Peer workflow decides whether a **pending** break-glass row may move to lifecycle **`active`** before **`activate`**. This is separate from create-time auto-approve when the profile catalog has `authorization.approval: none` ([approval-workflow.md](../platform/approval-workflow.md)).

| Plane  | Typical caller     | `{id}` in path                                                         |
| ------ | ------------------ | ---------------------------------------------------------------------- |
| Access | SRE laptop (SigV4) | `{deployment}/{request-id}` — deployment picks the regional Access URL |
| API    | Boundary task      | `{request-id}` only — `ZOA_API_URL` already scopes the target VPC      |

CLI today: laptop `zoa approve` / `zoa reject` → Access. Boundary **`zoa breakglass approve|reject`** (API) is planned; HTTP on the API Lambda is already wired. TA execution approve/reject returns **501** on both planes until the workflow epic. Handlers **probe break-glass, then executions** by UUID — provisional; see [approval workflow — UUID disambiguation](../platform/approval-workflow.md#approve--reject-same-uuid-how-does-the-system-know).

| Method | Path                   | Description                                                                |
| ------ | ---------------------- | -------------------------------------------------------------------------- |
| `POST` | `/api/v0/approve/{id}` | Approve pending break-glass request (see path rules above)                 |
| `POST` | `/api/v0/reject/{id}`  | Reject pending break-glass request (JSON body optional `comment` / `note`) |

---

## POST /api/v0/sessions/start

Start a new boundary session.

### Request Body

```json
{
  "deployment_name": "us-east-1",
  "target": "regional",
  "reason": "ROSAENG-1234",
  "timeout_hours": 4
}
```

| Field             | Type   | Required | Description                                                                |
| ----------------- | ------ | -------- | -------------------------------------------------------------------------- |
| `deployment_name` | string | Yes      | Deployment name (from `zoa deployments`)                                   |
| `target`          | string | Yes      | Target cluster ID (from `zoa targets`)                                     |
| `reason`          | string | Yes      | Jira ticket or PagerDuty incident (validated format)                       |
| `timeout_hours`   | int    | No       | Session duration in hours (default: max configured, bounded by server max) |

### Response

```json
{
  "session_id": "1989937d-0889-485d-b64e-facee9e0150d",
  "status": "active",
  "target": "regional",
  "task_arn": "arn:aws:ecs:us-east-1:123456789012:task/cluster/task-abc",
  "deadline": "2026-10-13T19:27:40.603274166Z",
  "region": "us-east-1"
}
```

On success, Access has already called `ecs:RunTask` for the boundary container in the target VPC. The session row is **`active`** with `task_arn` set before the response is returned.

### Error Responses

| Code | Reason                 | Description                                               |
| ---- | ---------------------- | --------------------------------------------------------- |
| 400  | `invalid_identity`     | Cannot extract SRE identity from authenticated caller ARN |
| 400  | `invalid_request`      | Invalid JSON body                                         |
| 400  | `missing_target`       | Target field is required                                  |
| 400  | `missing_reason`       | Reason is required                                        |
| 400  | `invalid_reason`       | Reason format invalid (must be Jira/PD format)            |
| 400  | `invalid_timeout`      | Timeout exceeds configured maximum                        |
| 404  | `target_not_found`     | Target not registered                                     |
| 502  | `ecs_error`            | Boundary `RunTask` failed                                 |
| 500  | `session_update_error` | Task started but session state update failed              |

---

## GET /api/v0/sessions

List sessions. Used by both `zoa session list` (own sessions) and `zoa session history` (all operators).

### Query Parameters

| Param      | Type   | Description                                                              |
| ---------- | ------ | ------------------------------------------------------------------------ |
| `mine`     | string | `true` for own sessions only (`zoa session list`)                        |
| `status`   | string | Filter by session status (`active`, `terminated`, `failed`, `creating`)  |
| `operator` | string | Filter by operator (not allowed with self-service session list)          |
| `target`   | string | Filter by target cluster                                                 |
| `since`    | string | Start of time window (duration: `1h`, `7d`; date: `2026-08-25`; RFC3339) |
| `until`    | string | End of time window (same formats as `since`; default: now)               |
| `limit`    | int    | Max results (default 50, max 200)                                        |

### Response

```json
{
  "items": [
    {
      "sessionId": "1989937d-0889-485d-b64e-facee9e0150d",
      "operator": "slopezma",
      "targetCluster": "regional",
      "reason": "ROSA-123567",
      "status": "terminated",
      "stopReason": "idleReaperStop",
      "createdAt": "2026-10-13T15:27:40.603274166Z",
      "deadline": "2026-10-13T19:27:40.603274166Z"
    }
  ],
  "count": 1
}
```

**Audit:** cross-operator queries (no `mine=true`) are recorded as `session_history`. Own-session list and single-session get are not audited.

---

## GET /api/v0/sessions/{id}

Get one session by UUID. Used by `zoa session get <deployment>/<session-id>` (Access Lambda resolves deployment for autodiscovery; the path uses the raw session id).

### Error Responses

| Code | Reason           | Description        |
| ---- | ---------------- | ------------------ |
| 404  | `not_found`      | Session not found  |
| 500  | `internal_error` | Store read failure |

---

## POST /api/v0/sessions/terminate/{id}

Terminate a session. Stops the ECS task if running and marks the session as terminated.

### Error Responses

| Code | Reason                  | Description                             |
| ---- | ----------------------- | --------------------------------------- |
| 403  | `forbidden`             | Only the session owner can terminate it |
| 404  | `not_found`             | Session not found                       |
| 409  | `invalid_status`        | Session is not active or creating       |
| 502  | `task_terminate_failed` | ECS StopTask failed                     |

---

## POST /api/v0/sessions/join/{id}

Join an **active** session that already has a boundary task (`task_arn` set on `session start`). Returns connection info and ECS Exec credentials scoped to that task only.

### Response

```json
{
  "session_id": "db4baeeb-c818-4c85-8cb7-fd07d15b9aac",
  "cluster": "arn:aws:ecs:us-east-1:123456789012:cluster/us-east-1-zoa-boundary",
  "task_arn": "arn:aws:ecs:us-east-1:123456789012:task/us-east-1-zoa-boundary/abc123",
  "region": "us-east-1",
  "container_name": "zoa-boundary",
  "exec_command": "runuser -u sre -- /bin/bash -l",
  "exec_credentials": {
    "access_key_id": "ASIA...",
    "secret_access_key": "...",
    "session_token": "...",
    "expiration": "2026-10-13T17:27:40Z"
  },
  "deadline": "2026-10-13T19:27:40.603274166Z"
}
```

### Error Responses

| Code | Reason              | Description                                 |
| ---- | ------------------- | ------------------------------------------- |
| 403  | `forbidden`         | Only the session owner can join             |
| 404  | `not_found`         | Session not found                           |
| 409  | `invalid_status`    | Session is not `active`                     |
| 409  | `session_not_ready` | Boundary task not provisioned (retry start) |

---

## POST /api/v0/sessions/exec-attached/{id}

Record that an ECS Exec session has attached. Called by the CLI after `session-manager-plugin` connects successfully.

### Request Body

```json
{
  "exec_session_id": "k7zkjuilu2vhsrp76e48ie3ciy"
}
```

### Error Responses

| Code | Reason                    | Description                                   |
| ---- | ------------------------- | --------------------------------------------- |
| 400  | `invalid_exec_session_id` | Exec session ID format invalid                |
| 403  | `forbidden`               | Only the session owner can record attachments |

---

# API Lambda — Trusted Action Plane

Served by the API Lambda (`HANDLER_MODE=api`) in each target VPC.

## Endpoints

### Health & Version

| Method | Path       | Description                                        |
| ------ | ---------- | -------------------------------------------------- |
| `GET`  | `/health`  | Health check (200 OK)                              |
| `GET`  | `/version` | Server version, commit, build time, target cluster |

### Audit

| Method | Path            | Description       |
| ------ | --------------- | ----------------- |
| `GET`  | `/api/v0/audit` | Query audit trail |

### Trusted Actions

| Method | Path                                   | Description                                  |
| ------ | -------------------------------------- | -------------------------------------------- |
| `GET`  | `/api/v0/trusted-actions`              | List all registered TAs                      |
| `GET`  | `/api/v0/trusted-actions/{action}`     | Describe a specific TA (params, scope, RBAC) |
| `POST` | `/api/v0/trusted-actions/{action}/run` | Execute a TA                                 |

### Executions

| Method | Path                                       | Description                           |
| ------ | ------------------------------------------ | ------------------------------------- |
| `GET`  | `/api/v0/trusted-actions/runs`             | List executions (with filters)        |
| `GET`  | `/api/v0/trusted-actions/runs/{id}`        | Get execution details                 |
| `GET`  | `/api/v0/trusted-actions/runs/{id}/output` | Download execution output (streaming) |
| `GET`  | `/api/v0/trusted-actions/runs/{id}/logs`   | Download execution logs (streaming)   |

<a id="break-glass"></a>

### Break-glass

Served on the **API Lambda** in each target VPC (`BREAKGLASS_TABLE` required). Identity and task binding match TA dispatch ([identity bridge](../platform/identity-bridge.md)). Shipped profiles use **`authorization.approval: none`** → create auto-approves in the same HTTP request ([approval-workflow.md](../platform/approval-workflow.md)).

| Method | Path                                        | Description                                                                     |
| ------ | ------------------------------------------- | ------------------------------------------------------------------------------- |
| `GET`  | `/api/v0/breakglass/profiles`               | List profiles (`?scope=kube\|aws`, `?type=read\|write\|elevated`) — not audited |
| `GET`  | `/api/v0/breakglass/profiles/{name}`        | Describe one profile — not audited                                              |
| `POST` | `/api/v0/breakglass/requests`               | Create request (JSON `profile`, `reason`)                                       |
| `GET`  | `/api/v0/breakglass/requests`               | List requests — see query params below                                          |
| `GET`  | `/api/v0/breakglass/requests/{id}`          | Get one request                                                                 |
| `POST` | `/api/v0/breakglass/requests/{id}/activate` | Provision kube/AWS creds for **this Lambda's target only**                      |
| `POST` | `/api/v0/approve/{id}`                      | Peer approve pending request (`{request-id}`; same handler as Access plane)     |
| `POST` | `/api/v0/reject/{id}`                       | Peer reject pending request                                                     |

**List semantics:** `GET …/requests?mine=true` returns only the authenticated operator's rows (CLI `zoa breakglass list`; **not** audited). Without `mine=true`, cross-operator history (`breakglass_history`; audited). Optional `?target=` filters `target_cluster`. **Default (no `target`)** returns **all targets** in the deployment table (RC + MCs) — filter on the CLI with `-t` when your boundary session is on one MC.

Break-glass JSON bodies use **snake_case** field names (`request_id`, `req_session_id`, `grant_expires_at`, …). Table output is described in [CLI reference — output formats](cli-reference.md#output-formats--o).

---

## GET /api/v0/audit

Query the audit trail. The store holds TA executions (API Lambda), session operations (Access Lambda), and **meta** API reads (listing runs, fetching artifacts, querying this endpoint). Each successful meta read appends one row (for example `audit_query` when you call this endpoint).

### Query Parameters

| Param      | Type   | Description                                                                                          |
| ---------- | ------ | ---------------------------------------------------------------------------------------------------- |
| `action`   | string | Filter by `action` field — TA name, `session_*`, or API meta actions (`audit_query`, `runs_list`, …) |
| `operator` | string | Filter by operator                                                                                   |
| `limit`    | int    | Max results (default 50)                                                                             |

### Audit `action` values

The `action` field is a **stable event type** for filtering (`zoa audit --action …`). It is not the HTTP path. High-volume **read-only catalog** calls are intentionally **not** audited (no row, no `action`).

| Audited? | Plane  | HTTP                                             | CLI                                        | `action` value                                |
| -------- | ------ | ------------------------------------------------ | ------------------------------------------ | --------------------------------------------- |
| Yes      | Access | `POST …/sessions/start`                          | `zoa session start`                        | `session_start`                               |
| Yes      | Access | `POST …/sessions/join/{id}`                      | `zoa session join`                         | `session_join`                                |
| Yes      | Access | `POST …/sessions/terminate/{id}`                 | `zoa session terminate`                    | `session_terminate`                           |
| Yes      | Access | `POST …/sessions/exec-attached/{id}`             | (CLI after Exec attach)                    | `session_exec_attached`                       |
| Yes      | Access | `GET …/sessions` (no `mine=true`)                | `zoa session history`                      | `session_history`                             |
| No       | Access | `GET …/sessions?mine=true`                       | `zoa session list`                         | — (self-service; avoid noise)                 |
| No       | Access | `GET …/sessions/{id}`                            | `zoa session get`                          | — (self-service)                              |
| No       | Access | `GET …/targets`                                  | `zoa targets`                              | — (read-only catalog)                         |
| No       | Access | `GET /health`, `GET /version`                    | —                                          | —                                             |
| Yes      | API    | `POST …/trusted-actions/{ta}/run`                | `zoa action run`                           | **TA registry name** (e.g. `get_db_resource`) |
| Yes      | API    | `GET …/trusted-actions/runs` (no `mine=true`)    | `zoa action history`                       | `runs_list`                                   |
| No       | API    | `GET …/trusted-actions/runs?mine=true`           | `zoa action list`                          | — (self-service)                              |
| Yes      | API    | `GET …/trusted-actions/runs/{id}`                | `zoa action get`                           | `run_get`                                     |
| Yes      | API    | `GET …/runs/{id}/output`                         | `zoa action output`, `zoa action download` | `run_output`                                  |
| Yes      | API    | `GET …/runs/{id}/logs`                           | `zoa action logs`                          | `run_logs`                                    |
| Yes      | API    | `GET /api/v0/audit`                              | `zoa audit`                                | `audit_query`                                 |
| No       | API    | `GET …/trusted-actions`                          | `zoa action catalog`                       | — (read-only catalog)                         |
| No       | API    | `GET …/trusted-actions/{action}`                 | `zoa action describe`                      | — (read-only catalog)                         |
| No       | API    | `GET /health`, `GET /version`                    | —                                          | —                                             |
| Yes      | API    | `POST …/breakglass/requests`                     | `zoa breakglass request`                   | `breakglass_request`                          |
| Yes      | API    | `POST …/breakglass/requests/{id}/activate`       | `zoa breakglass activate`                  | `breakglass_activate`                         |
| Yes      | API    | `GET …/breakglass/requests` (no `mine=true`)     | `zoa breakglass history`                   | `breakglass_history`                          |
| No       | API    | `GET …/breakglass/requests?mine=true`            | `zoa breakglass list`                      | — (self-service)                              |
| No       | API    | `GET …/breakglass/profiles`, `…/profiles/{name}` | `zoa breakglass catalog`, `describe`       | — (read-only catalog)                         |

**Families:** `session_*` = Access session plane; TA name = Trusted Action dispatch; `runs_*` / `run_*` = execution reads; `breakglass_*` = break-glass lifecycle; `audit_query` = querying the audit index itself.

### Response

```json
{
  "items": [
    {
      "timestamp": "2026-08-17T10:08:38.000Z",
      "method": "POST",
      "path": "/api/v0/trusted-actions/list_eks_clusters/run",
      "status_code": 202,
      "operator": "slopezma",
      "action": "list_eks_clusters",
      "target_cluster": "regional",
      "reason": "ROSAENG-1234",
      "execution_id": "d5b57bf2-1bdb-42bf-9607-8abf47d5331c"
    }
  ]
}
```

---

## POST /api/v0/trusted-actions/{action}/run

Execute a Trusted Action. Called from inside the boundary via `zoa action run`.

### Request Body

```json
{
  "reason": "ROSAENG-1234",
  "params": {
    "namespace": "kube-system",
    "resource": "pods"
  },
  "force": false,
  "dry_run": false,
  "execution_mode": "sync",
  "timeout_seconds": 60
}
```

| Field             | Type   | Required      | Description                                                                                                                                      |
| ----------------- | ------ | ------------- | ------------------------------------------------------------------------------------------------------------------------------------------------ |
| `reason`          | string | Yes           | Jira issue or PagerDuty incident (e.g. `ROSAENG-1234`, `#123456`)                                                                                |
| `params`          | object | Depends on TA | Key-value parameters for the TA                                                                                                                  |
| `force`           | bool   | No            | Bypass write cooldown (write TAs), max concurrent limit (all TAs), and TA-level safety checks (e.g., owner reference protection in `delete_pod`) |
| `dry_run`         | bool   | No            | Execute the TA's DryRunAction instead                                                                                                            |
| `execution_mode`  | string | No            | Override TA's default mode (`sync` or `async`)                                                                                                   |
| `timeout_seconds` | int    | No            | Override TA's default timeout (bounded by server max)                                                                                            |

### Response (sync, success)

```json
{
  "id": "601a65eb-48bb-4afd-b290-1577be5b1812",
  "status": "succeeded",
  "target": "regional",
  "executed_action": "get_resource",
  "execution_mode": "sync"
}
```

### Response (async, dispatched)

```json
{
  "id": "adb1e392-fb6e-4b0e-a05e-dae54c1ac835",
  "status": "dispatched",
  "target": "regional",
  "executed_action": "get_resource",
  "execution_mode": "async"
}
```

### Error Responses

| Code | Reason                              | Description                                                   |
| ---- | ----------------------------------- | ------------------------------------------------------------- |
| 400  | `invalid_body`                      | Request body parse failure                                    |
| 400  | `invalid_params`                    | Missing required param or unknown param                       |
| 400  | `missing_reason` / `invalid_reason` | Reason missing or format invalid                              |
| 401  | `unauthenticated`                   | Request reached handler without SigV4 IAM authorizer identity |
| 400  | `timeout_exceeded`                  | Requested timeout exceeds server maximum                      |
| 404  | `action_not_found`                  | TA not registered                                             |
| 429  | `write_cooldown`                    | Write action executed too recently (use `force=true`)         |
| 429  | `max_concurrent`                    | Too many active executions on target                          |

---

## GET /api/v0/trusted-actions/runs/{id}

Get execution details.

### Response

```json
{
  "id": "601a65eb-48bb-4afd-b290-1577be5b1812",
  "action": "get_resource",
  "target_cluster": "regional",
  "status": "succeeded",
  "execution_mode": "sync",
  "scope": "kube",
  "type": "read",
  "dry_run": false,
  "reason": "ROSAENG-1234",
  "operator": "slopezma",
  "params": { "namespace": "kube-system", "resource": "pods" },
  "revision": "df90d53",
  "created_at": "2026-08-17T10:08:29.123Z",
  "dispatched_at": "2026-08-17T10:08:29.123Z",
  "completed_at": "2026-08-17T10:08:29.456Z",
  "duration_ms": 333,
  "output_bytes": 883,
  "log_bytes": 1024
}
```

### Statuses

| Status       | Meaning                       |
| ------------ | ----------------------------- |
| `dispatched` | Created, awaiting execution   |
| `succeeded`  | Completed successfully        |
| `failed`     | Execution failed (check logs) |
| `timed_out`  | Exceeded timeout deadline     |

---

## GET /api/v0/trusted-actions/runs

List executions with optional filters. **`mine=true`** scopes to the authenticated operator (`zoa action list`; not audited). Without `mine`, cross-operator history (`zoa action history`; audited as `runs_list`).

### Query Parameters

| Param             | Type   | Description                                                    |
| ----------------- | ------ | -------------------------------------------------------------- |
| `mine`            | string | `true` for caller's executions only (`zoa action list`)        |
| `operator`        | string | Filter operator (**history** only; forbidden with `mine=true`) |
| `status`          | string | Filter by status                                               |
| `action`          | string | Filter by action name                                          |
| `target`          | string | Filter by target cluster                                       |
| `scope`           | string | `kube` or `aws`                                                |
| `type`            | string | `read` or `write`                                              |
| `execution_mode`  | string | `sync` or `async`                                              |
| `dry_run`         | string | `true` — dry-run executions only                               |
| `force`           | string | `true` — forced executions only                                |
| `since` / `until` | string | Time window (duration, date, or RFC3339; same as session list) |
| `limit`           | int    | Max results (default 50, max 100)                              |

---

## GET /api/v0/trusted-actions/runs/{id}/output

Stream the execution's output artifact from S3. Returns raw JSON.

Used by `zoa action output <id>` and `zoa action download <id>`.

---

## GET /api/v0/trusted-actions/runs/{id}/logs

Stream the execution's log artifact from S3. Returns plain text.

Used by `zoa action logs <id>`.

---

## GET /api/v0/trusted-actions

List all registered Trusted Actions.

### Query Parameters

| Param   | Type   | Description                                             |
| ------- | ------ | ------------------------------------------------------- |
| `scope` | string | Credential surface: `kube`, `aws`                       |
| `type`  | string | Privilege: `read`, `write` (`elevated` rejected for TA) |

### Response

```json
{
  "items": [
    {
      "name": "get_resource",
      "scope": "kube",
      "type": "read",
      "execution_mode": "sync",
      "description": "Get or list Kubernetes resources..."
    }
  ]
}
```

---

## GET /api/v0/trusted-actions/{action}

Describe a specific TA including parameters, RBAC, and metadata.

### Response

```json
{
  "name": "get_resource",
  "scope": "kube",
  "type": "read",
  "execution_mode": "sync",
  "description": "Get or list Kubernetes resources...",
  "timeout_seconds": 60,
  "parameters": [
    { "name": "resource", "required": true, "description": "Resource type" },
    {
      "name": "namespace",
      "required": false,
      "description": "Target namespace"
    }
  ],
  "authorization": {
    "approval": "none"
  }
}
```

---

## POST /api/v0/breakglass/requests

Create a break-glass request from the boundary. Target cluster and type come from the API Lambda config (`TARGET_CLUSTER`, `ZOA_TARGET_TYPE`), not from the JSON body.

### Request Body

```json
{
  "profile": "kube_read",
  "reason": "ROSAENG-12345"
}
```

| Field     | Type   | Required | Description                                           |
| --------- | ------ | -------- | ----------------------------------------------------- |
| `profile` | string | Yes      | Catalog profile name (`kube_read`, `aws_elevated`, …) |
| `reason`  | string | Yes      | Jira / PagerDuty ticket (same rules as TA `reason`)   |

### Response (201)

Returns the request row (snake_case JSON). When the profile catalog has `approval: none`, the same request transitions to `status=active` and `approval=approved` before the response is sent.

Key fields: `request_id`, `profile`, `target_cluster`, `target_type`, `status`, `approval`, `request_expires_at`, `grant_expires_at` (after approve), `req_session_id`, `req_task_id`, `req_signer_arn`, `activate_events` (empty until activate).

---

## GET /api/v0/breakglass/requests

List break-glass requests.

### Query Parameters

| Param           | Type   | Description                                                      |
| --------------- | ------ | ---------------------------------------------------------------- |
| `mine`          | bool   | `true` — caller's requests only (required for self-service list) |
| `target`        | string | Filter `target_cluster`                                          |
| `profile`       | string | Filter profile name                                              |
| `status`        | string | Lifecycle: `pending`, `active`, `expired`, `denied`, or `all`    |
| `approval`      | string | Workflow: `pending`, `approved`, `rejected`, or `all`            |
| `operator`      | string | Filter operator (history only; forbidden with `mine=true`)       |
| `decided_by`    | string | Peer approver                                                    |
| `since`         | string | `created_at` lower bound (RFC3339 or relative)                   |
| `decided_since` | string | `decided_at` lower bound                                         |
| `until`         | string | `created_at` upper bound                                         |
| `limit`         | int    | Max rows (default 50, cap 200)                                   |

---

## POST /api/v0/breakglass/requests/{id}/activate

Provision scoped **kube** and/or **aws** credentials for interactive use. Caller must be the **same operator** who created the request. Grant must be `status=active`, `approval=approved`, and `now < grant_expires_at`. Grant `target_cluster` must equal this Lambda's `TARGET_CLUSTER`.

### Response (200)

JSON includes `kind: "breakglass"`, `status: "ready"`, credential expiry fields, and optional nested `kube` / `aws` objects (tokens and keys — treat as secrets). Appends one entry to `activate_events` on the stored row.

Re-running activate before credential expiry refreshes kube token / STS session while the grant remains active (CLI: `zoa breakglass activate <same-id>`).

---

<a id="break-glass-http-errors"></a>

## Break-glass HTTP errors

All errors use the shared envelope: `{ "error": { "code": "<reason>", "message": "…" } }`. CLI surfaces the same `code` in stderr.

### Create / get / list (API Lambda)

| Code                                | HTTP | When                                                                                                                                  |
| ----------------------------------- | ---- | ------------------------------------------------------------------------------------------------------------------------------------- |
| `invalid_request`                   | 400  | Bad JSON or missing `profile`                                                                                                         |
| `missing_reason` / `invalid_reason` | 400  | Reason validation (`pkg/reason`)                                                                                                      |
| `invalid_query`                     | 400  | `operator` filter with `mine=true`                                                                                                    |
| `unauthorized`                      | 401  | Could not resolve operator identity                                                                                                   |
| `not_found`                         | 404  | Unknown profile or request id                                                                                                         |
| `grant_already_active`              | 409  | Same operator already has an activatable grant for this profile+target — response includes existing `request_id` and `next_step` hint |
| `internal_error`                    | 500  | Store or auto-approve failure                                                                                                         |

### Activate (API Lambda)

| Code                | HTTP | When                                                                               |
| ------------------- | ---- | ---------------------------------------------------------------------------------- |
| `not_found`         | 404  | Unknown request id                                                                 |
| `grant_not_active`  | 409  | Lifecycle not `active` (pending, expired, denied)                                  |
| `not_approved`      | 409  | `approval` ≠ `approved`                                                            |
| `grant_too_short`   | 409  | Remaining grant time below minimum for kube (10m) or aws (15m) credential issuance |
| `operator_mismatch` | 403  | Authenticated operator ≠ request owner                                             |
| `target_mismatch`   | 403  | Grant `target_cluster` ≠ this API Lambda target (e.g. RC grant from MC boundary)   |
| `grant_expired`     | 410  | Past `grant_expires_at`                                                            |
| `provision_failed`  | 500  | RBAC / STS / token issuance error                                                  |

### Approve / reject (Access or API Lambda)

| Code                  | HTTP | When                                                          |
| --------------------- | ---- | ------------------------------------------------------------- |
| `invalid_request`     | 400  | Missing id                                                    |
| `deployment_mismatch` | 400  | Compound id deployment ≠ Access deployment                    |
| `not_found`           | 404  | No break-glass row (and no TA row for legacy `/approve/{id}`) |
| `invalid_status`      | 409  | Not `pending`                                                 |
| `request_expired`     | 410  | Past `request_expires_at` while still pending                 |
| `self_approval`       | 403  | Requester cannot approve own request (peer workflow)          |
| `note_required`       | 400  | Profile policy requires decision note                         |
| `unauthorized`        | 401  | Could not resolve approver identity                           |
| `not_implemented`     | 501  | TA execution approve/reject (not break-glass)                 |

See also [approval-workflow.md](../platform/approval-workflow.md) for lifecycle vs approval columns and worker reconcile.
