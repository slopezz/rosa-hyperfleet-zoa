# ZOA Observability

ZOA observability has two pillars: **metrics** (CloudWatch EMF and native AWS
metrics → Thanos) for dashboards and alerts, and **logs** (CloudWatch Logs) for
debugging individual executions and operator sessions.

## Metrics Pipeline

Application metrics are published to CloudWatch namespace **`ZOA`** via EMF
(Lambda stdout → CloudWatch Logs → CloudWatch Metrics). **YACE** scrapes those
custom metrics and native AWS metrics (Lambda, DynamoDB, SQS, ECS Container
Insights) from regional and management cluster accounts into Prometheus → Thanos
on the RC.

```mermaid
flowchart LR
    A["Lambda (EMF stdout)"] --> B["CloudWatch Logs"]
    B --> C["CloudWatch Metrics ZOA"]
    C --> D["YACE 120s scrape"]
    N["Native AWS metrics"] --> D
    D --> E["Prometheus"]
    E --> F["Thanos"]
```

**Expected end-to-end latency**: 5–7 minutes from EMF emission to metric
availability in Thanos. This is the sum of CloudWatch log ingestion (~1 min),
CloudWatch Metrics aggregation (~1–2 min), YACE scrape interval (120s), and
Prometheus scrape + remote-write (~30s).

## EMF Metrics Catalog

EMF helpers live in `pkg/metrics/emf.go`; HTTP/TA/worker emits in
`pkg/metrics/routes.go`; break-glass business emits in `pkg/metrics/grant.go`.
YACE exposes CloudWatch metrics as Prometheus series:
`aws_zoa_<metric_snake_case>_<statistic>`.

**CamelCase-to-snake_case gotcha**: YACE treats consecutive uppercase letters as
one token. GC-prefixed names become `gclast_run`, `gcduration`, etc. (not
`gc_last_run`).

Duration metrics are scraped with **Average** and **p99** in YACE; dashboards
and SLO panels typically use the `_p99` series.

| CloudWatch name             | Prometheus name (typical)                  |
| --------------------------- | ------------------------------------------ |
| `GCLastRun`                 | `aws_zoa_gclast_run_maximum`               |
| `GCDuration`                | `aws_zoa_gcduration_average`               |
| `GCErrors`                  | `aws_zoa_gcerrors_sum`                     |
| `GCCleanedResources`        | `aws_zoa_gccleaned_resources_sum`          |
| `ReconcilerLastRun`         | `aws_zoa_reconciler_last_run_maximum`      |
| `ReconcilerDuration`        | `aws_zoa_reconciler_duration_p99`          |
| `ReconcilerErrors`          | `aws_zoa_reconciler_errors_sum`            |
| `ReaperLastRun`             | `aws_zoa_reaper_last_run_maximum`          |
| `ReaperDuration`            | `aws_zoa_reaper_duration_p99`              |
| `ReaperErrors`              | `aws_zoa_reaper_errors_sum`                |
| `ExecutionCount`            | `aws_zoa_execution_count_sum`              |
| `ExecutionDuration`         | `aws_zoa_execution_duration_p99`           |
| `GrantCount`                | `aws_zoa_grant_count_sum`                  |
| `HttpRequestCount`          | `aws_zoa_http_request_count_sum`           |
| `HttpRequestDuration`       | `aws_zoa_http_request_duration_p99`        |
| `RejectionCount`            | `aws_zoa_rejection_count_sum`              |
| `CircuitBreakerStateChange` | `aws_zoa_circuit_breaker_state_change_sum` |
| `IdentityBridgeLookup`      | `aws_zoa_identity_bridge_lookup_sum`       |

### Emit functions

| Function                        | Dimensions                                                                    | When emitted                                                                              |
| ------------------------------- | ----------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| `EmitHTTPRequest`               | Cluster, HandlerMode=`api`, Method, RouteTemplate, StatusClass                | Every API Lambda request                                                                  |
| `EmitAccessHTTPRequest`         | Cluster (see below), HandlerMode=`access`, Method, RouteTemplate, StatusClass | Every Access Lambda request                                                               |
| `EmitExecution`                 | Cluster, Action, Status, Mode, Scope, Type                                    | Terminal TA state                                                                         |
| `EmitGrant`                     | Cluster, Profile, Status, Approval, Scope, Type; **`Step` when set**          | Break-glass create (`request`), activate attempts (`activate`), worker expire (no `Step`) |
| `EmitRejection`                 | Cluster, Reason                                                               | Cooldown, validation, etc.                                                                |
| `EmitReconciler` / `EmitGC`     | Cluster, HandlerMode                                                          | Worker reconciler / GC ticks                                                              |
| `EmitReaper`                    | Cluster, HandlerMode                                                          | Worker session reaper tick (~5m)                                                          |
| `EmitIdentityBridgeLookup`      | Cluster, Outcome (`hit`, `miss`, `error`, `skipped`)                          | API TA dispatch identity resolution                                                       |
| `EmitGCCleaned`                 | Cluster, ResourceType                                                         | GC cleaned a K8s object                                                                   |
| `EmitCircuitBreakerStateChange` | Cluster, State                                                                | Circuit breaker open/close                                                                |

**Access HTTP `Cluster` dimension**

- **Session routes** (start, join, terminate, exec-attached): ZOA **target id** (same as audit `TARGET`, e.g. `regional` or `mc01`).
- **Deployment routes** (`/health`, `/version`, targets list, sessions list/history): **`DEPLOYMENT_NAME`** (regional deployment id).

The Grafana dashboard filters session Access traffic with `$cluster`; deployment
routes are shown separately. The **Access Availability** SLO stat aggregates all
Access HTTP fleet-wide (not filtered by the Cluster dropdown).

**Identity bridge**

- Emitted on the **API** Lambda when resolving operator identity from a boundary task role.
- **`skipped`**: caller did not use the bridge path (e.g. direct API URL from laptop/e2e) — excluded from the hit-rate SLO.
- **`hit` / `miss` / `error`**: SLO is `hit / (hit + miss + error)`.

### Time series shape

YACE exposes EMF dimensions as Prometheus labels (`dimension_Cluster`, `dimension_HandlerMode`,
`dimension_RouteTemplate`, etc.). MC metrics also carry federation labels such as `cluster` and
`cluster_type` after remote-write to Thanos. The dashboard **`$cluster`** variable filters on the
Prometheus `cluster` label (aligned with EMF **`Cluster`** for most TA/API/worker series).

The EMF **`Cluster`** value is the ZOA **target id** (RC or MC VPC id, e.g. `regional` or
`mc01`; ephemeral layouts use ids such as `eph-<build>-regional` and `eph-<build>-mc01`)
for API Lambdas, Worker ticks, TA executions, and identity-bridge lookups.
**Access HTTP is mixed:** session routes use the session **target id**; deployment-wide routes
use **`DEPLOYMENT_NAME`** instead (see above). Those deployment-scoped series **do not** appear
when you filter only a target id in `$cluster` — the Access availability SLO stat sums all
Access HTTP fleet-wide for that reason.

**YACE `Sum` is a period gauge, not a Prometheus counter.** For EMF metrics exported with the
**Sum** statistic (`HttpRequestCount`, `ExecutionCount`, and other count-style EMF names in the
catalog table), YACE publishes CloudWatch’s period sum (120s scrape). An instant query on those
series often reads **0** between bursts of traffic. Dashboards and ad-hoc checks should use
**`sum_over_time(...[$__range])`** (or a range vector in Explore), matching `zoa.json` range
panels. Recording rules evaluate on the **latest scraped gauge**; when a cluster is idle,
ratio rules can yield empty/`NaN` series (for example 0/0), which **suppresses** SLO alerts —
by design together with traffic guards in `zoa.yaml`.

| Metric (CloudWatch)                           | Typical Prometheus prefix                                      | `Cluster` / scope                    | Other dimensions (high level)                   | YACE stats (typical)               |
| --------------------------------------------- | -------------------------------------------------------------- | ------------------------------------ | ----------------------------------------------- | ---------------------------------- |
| `HttpRequestCount`                            | `aws_zoa_http_request_count_sum`                               | Target id; Access also deployment id | HandlerMode, Method, RouteTemplate, StatusClass | Sum; duration Avg/p99              |
| `HttpRequestDuration`                         | `aws_zoa_http_request_duration_*`                              | Same as count                        | Same                                            | Average, p99                       |
| `ExecutionCount`                              | `aws_zoa_execution_count_sum`                                  | Target id                            | Action, Status, Mode, Scope, Type               | Sum                                |
| `ExecutionDuration`                           | `aws_zoa_execution_duration_*`                                 | Target id                            | Action, Status, Mode, Scope, Type               | Average, p99                       |
| `GrantCount`                                  | `aws_zoa_grant_count_sum`                                      | Target id                            | Step, Profile, Status, Approval, Scope, Type    | Sum                                |
| `IdentityBridgeLookup`                        | `aws_zoa_identity_bridge_lookup_sum`                           | Target id (API)                      | Outcome (`hit`, `miss`, `error`, `skipped`)     | Sum                                |
| `Reconciler*` / `GCLastRun` / `ReaperLastRun` | `aws_zoa_reconciler_*`, `aws_zoa_gclast_*`, `aws_zoa_reaper_*` | Target id (Worker)                   | HandlerMode on ticks                            | Sum / Max; GC & reaper 600s period |
| `RejectionCount`                              | `aws_zoa_rejection_count_sum`                                  | Target id                            | Reason                                          | Sum                                |

**Route templates** (HTTP count/duration): low-cardinality paths from `metrics.NormalizeRoute` —
e.g. `POST /api/v0/sessions/start`, `GET /api/v0/targets`, `POST /api/v0/trusted-actions/{action}/run`,
`POST /api/v0/breakglass/{profile}/requests`, `POST /api/v0/breakglass/requests/{id}/activate`
— not raw URLs with session UUIDs, request ids, or catalog names in path segments (see audit
`path` shapes in [API reference — audit](../reference/api-reference.md#get-apiv0audit)).

**Non-EMF (platform YACE):** `AWS/Lambda` for `*-zoa-api` and `*-zoa-worker` (per `tag_Cluster`);
regional `*-zoa-access` is one function per RC deployment; **`ECS/ContainerInsights` `TaskCount`**
on `{target_id}-zoa-boundary`. Configured in **rosa-seaplane** `cloudwatch-exporter` values, not in
this repo.

### Cost model

EMF custom metrics are billed by CloudWatch at roughly **~$0.30/custom metric/month**
(unique metric name + dimension set). Native AWS metrics scraped by YACE (Lambda,
DynamoDB, SQS, ECS) do not use that EMF price; you pay mainly **YACE/CW API**
scrape cost instead.

#### Time series cardinality (per target VPC)

Each **MC** and the **RC API/worker VPC** (`regional`) has its own EMF `Cluster`
dimension. **Access** HTTP is billed once per **RC deployment**, not per MC.

CloudWatch bills **~$0.30/custom metric/month** for each **time series** (metric
name + full dimension set) that **received at least one datapoint in that month**.
Unwarmed combinations cost **$0**.

**Min vs max (how to read the table):**

|                 | **Min (typical happy path)**                                                                                               | **Max (billing ceiling)**                                 |
| --------------- | -------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------- |
| Meaning         | Series you **usually** warm in a quiet month                                                                               | Series if **every** allowed dim value fires at least once |
| HTTP example    | Most traffic is **2xx** on the routes you actually use → one `StatusClass` per active `RouteTemplate` (× Count + Duration) | **All** templates × **all 5** `StatusClass` × 2 names     |
| TA example      | One terminal **`Status`** per action you run (often `succeeded` only) × 2 metric names                                     | **`N_actions` × 3 statuses** × 2 names                    |
| BG `GrantCount` | Few **profiles** and lifecycle states you really hit                                                                       | `Step × Status × Approval × Profile` full cross-product   |

**HTTP does not grow with TA or break-glass catalog size.** `NormalizeRoute` maps
catalog segments to `{action}`, `{profile}`, `{id}` — not raw action/profile names
on HTTP dims.

| Bucket            | Max formula                                                                    | Series **min** (napkin)                | Series **max** (napkin)     | Grows when                                                               |
| ----------------- | ------------------------------------------------------------------------------ | -------------------------------------- | --------------------------- | ------------------------------------------------------------------------ |
| Worker ticks      | 3 ticks × 3 metric names                                                       | **9**                                  | **9**                       | Never (min = max)                                                        |
| API HTTP          | `T` templates × 5 `StatusClass` × 2 names (`T≈19` with profile-in-path create) | **~40** (`~10` routes × 2xx × 2 names) | **~190**                    | New API routes (`T`↑)                                                    |
| Rejections        | 5 `Reason`                                                                     | **~1–2**                               | **5**                       | —                                                                        |
| Circuit breaker   | 3 `State`                                                                      | **0–1**                                | **3**                       | Rare transitions                                                         |
| Identity bridge   | 4 `Outcome`                                                                    | **~2–3**                               | **4**                       | —                                                                        |
| GC cleaned        | 4 `ResourceType`                                                               | **0–2**                                | **4**                       | Sparse                                                                   |
| TA business       | `N_actions × N_status × 2` (`N_actions≈11`, `N_status≤3`)                      | **~22** (11 × `succeeded` × 2)         | **~66**                     | New **actions**                                                          |
| Sessions business | —                                                                              | **0**                                  | **0**                       | —                                                                        |
| BG business       | `Step(2)×Status(5)×Approval(3)×Profile(6)` (+ expire omits **Step**)           | **~15–40** (low BG churn)              | **~180** per API target VPC | Profiles exercised × request/activate; expire adds tuples without `Step` |

**Stack napkin per API/worker target VPC (≈11 TA actions):**

|                                   | Series     | EMF @ $0.30 |
| --------------------------------- | ---------- | ----------- |
| **Min** (healthy month, light BG) | **~75–95** | **~$23–29** |
| **Max** (every dim warmed once)   | **~290**   | **~$87**    |

Add **~$5–12/month** EMF for **Access** HTTP on the RC deployment (min lower if
few session targets; max **~100** series per active target id × 2 names × 5 classes).

**TA cost rule of thumb:** ~**$2–3/month per action** in normal use (one status
lane), not $0.30 × full `N_status` cross-product.

**Fleet planning:** use **max** for capacity quotes and worst-case budgets; use
**min** for “everything green” steady state. Count live series in the CloudWatch
console when you need an exact number.

Platform YACE also scrapes non-EMF series used on the ZOA dashboard; see **Time series shape**
above and `cloudwatch-exporter` in **rosa-seaplane**.

## Recording Rules, Alerts, and Dashboard

Recording rules, alerting rules, and the Grafana **ZOA** dashboard live in
[`rosa-seaplane`](https://github.com/openshift-online/rosa-seaplane):

| What                       | Source of truth                                                                                                                                                                                    |
| -------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Recording rules and alerts | [`argocd/config/regional-cluster/alerting-rules/templates/zoa.yaml`](https://github.com/openshift-online/rosa-seaplane/blob/main/argocd/config/regional-cluster/alerting-rules/templates/zoa.yaml) |
| Dashboard                  | [`argocd/config/regional-cluster/grafana/dashboards/zoa/zoa.json`](https://github.com/openshift-online/rosa-seaplane/blob/main/argocd/config/regional-cluster/grafana/dashboards/zoa/zoa.json)     |
| YACE scrape config (RC)    | [`argocd/config/regional-cluster/cloudwatch-exporter/values.yaml`](https://github.com/openshift-online/rosa-seaplane/blob/main/argocd/config/regional-cluster/cloudwatch-exporter/values.yaml)     |
| YACE scrape config (MC)    | [`argocd/config/management-cluster/cloudwatch-exporter/values.yaml`](https://github.com/openshift-online/rosa-seaplane/blob/main/argocd/config/management-cluster/cloudwatch-exporter/values.yaml) |

Refer to those files for the definitive list of rule names, alert thresholds,
`for` durations, and PromQL expressions. Below is the design philosophy — the
_why_ behind the choices, which changes less often than the _what_.

### Recording rules

Recording rules pre-compute values consumed by alerts and dashboard panels.
They fall into three categories:

- **SLO ratios** — Global TA success rate (`zoa:ta_success_rate`). API HTTP
  availability (`zoa:api_availability`, HandlerMode=`api`). **Access** HTTP
  availability (`zoa:access_availability`, HandlerMode=`access`). **Break-glass**
  HTTP availability on create and activate routes (`zoa:bg_request_availability`,
  `zoa:bg_activate_availability` — 1 − 5xx/total per normalized route; 4xx do
  not burn the SLI). **Combined Lambda** error and throttle rates per cluster
  (`zoa:lambda_error_rate`, `zoa:lambda_throttle_rate` from `zoa:lambda_*_combined`,
  api/worker plus regional Access). **Identity bridge** hit rate
  (`zoa:identity_bridge_hit_rate`: `hit / (hit + miss + error)`; `skipped` not in
  the denominator).
- **Tick health** — Gap-filled last-run timestamps and `changes()` counts for
  **reconciler**, **GC**, and **reaper** (`zoa:*_last_run`, `zoa:*_tick_count`).
  CloudWatch EMF metrics have natural gaps in the 5–10 minute scrape/aggregation
  cycle; `last_over_time()` in the recording rules fills those gaps so stall
  alerts and worker panels have a value between ticks.
- **Traffic guards** — Total TA execution volume (`zoa:ta_total_executions`) and
  combined Lambda invocations (`zoa:lambda_invocations_combined`) so SLO and
  Lambda alerts suppress false positives on idle or nearly idle clusters.

SLO **target numbers** (e.g. 99% API/Access/break-glass HTTP routes, 95% TA and bridge) are in
`alerting-rules/values.yaml`, not hard-coded in this doc.

### Alerting philosophy

Two severity levels:

- **Critical** (page oncall) — ZOA's operational capability is lost. Reserved for
  **total TA failure** (dependency outage; backstop below individual SLO) and
  **reconciler stall** (async pipeline stops advancing — silent failure mode).
  These require human intervention to restore ZOA's ability to respond to
  incidents.
- **Warning** (Slack / ticket) — Degradation that needs attention but is not an
  immediate customer-facing risk. Includes **SLO breaches** (TA success, API and
  Access HTTP availability, **break-glass request/activate HTTP availability**,
  identity-bridge hit rate), **combined Lambda** high
  error or throttle rate, **worker tick stalls** (GC, reaper — same family as
  reconciler stall but lower urgency), **sustained worker tick phase errors**
  (EMF counters on reconciler/GC/reaper ticks), DLQ growth, DynamoDB throttling,
  and circuit-breaker flapping.

Design constraints for a fleet of 40+ regions:

- Alerts aggregate **per cluster** (Prometheus `cluster` / target id), not per TA
  action or Lambda function — oncall burden stays proportional to regions, not
  to action count. Drill-down is via the **ZOA** dashboard and CloudWatch Logs
  (function name, route, action).
- **SLO and Lambda alerts** include **traffic guards** (minimum executions or
  invocations) so idle clusters do not page on a single failed request or a
  handful of Lambda invocations.
- **`for` durations** are long enough to absorb the **5–7 minute** CloudWatch →
  YACE → Thanos pipeline delay (often 15–20 minutes on warnings; stall critical
  uses shorter `for` but stricter staleness logic — see `zoa.yaml`).
- Every alert carries a **`runbook`** annotation with troubleshooting steps;
  treat those as the operator-facing detail that can evolve into SOPs.

**Authoritative list:** names, PromQL, thresholds, and `for` for every rule are
only in [`zoa.yaml`](https://github.com/openshift-online/rosa-seaplane/blob/main/argocd/config/regional-cluster/alerting-rules/templates/zoa.yaml).
Do not duplicate them here.

**Native AWS caveat:** DynamoDB **`ThrottledRequests`** may not exist in
CloudWatch until AWS has recorded at least one throttle (on-demand tables often
show **no data** while healthy). The warning alert and dashboard panel are
correct; empty series means no throttles observed, not a misconfigured metric
name in YACE.

### Dashboard sections

The live layout is in `zoa.json`. At a high level:

- **ZOA SLO Overview** — Stat panels over the **dashboard time range** (not the
  same rolling window as Thanos `for`): Access availability, API availability,
  identity-bridge hit rate, TA success rate, **break-glass HTTP** create/activate
  availability (non-5xx on those routes), combined Lambda error
  rate; second row: **Max boundary sessions** (per-cluster ECS TaskCount max
  in range, summed when Cluster=All), TA execution count,
  **GrantCount** request/activate totals, sync/async execution P99, DLQ depth.
  Ratio stats need traffic in-range; DLQ/P99 are point-in-time at range end where
  noted in panel descriptions.
- **ZOA Activity Overview** — Executions by cluster, status, scope, type, mode;
  boundary sessions by cluster; **GrantCount** bars by cluster, status, approval,
  step, profile, and scope (`$cluster` / `$profile` on grant panels).
- **ZOA Trusted Action Executions** — Per-action count, duration, rejections
  (respects `$action` and `$cluster`).
- **ZOA Break-glass Grant Operations** — GrantCount over time by profile and
  status, step, or approval (respects `$cluster` and `$profile`).
- **ZOA HTTP API (Trusted Actions & Break-glass)** — API Lambda
  (HandlerMode=`api`): TA and break-glass routes; requests by route and status,
  5xx vs 4xx, P99 duration, **identity bridge** lookups by outcome.
- **ZOA Access & Boundary sessions HTTP API** — Access Lambda HTTP: session vs
  deployment routes, status breakdown (see Access `Cluster` dimension above).
- **ZOA Workers** — Reconciler / GC / **reaper** duration and errors, tick
  health, circuit breaker state changes.
- **Infrastructure** — **Lambda**: invocations, errors, duration p99,
  **throttles** (api/worker via `tag_Cluster` + Access on RC; same pattern on
  all four panels). **DLQ** depth and age. **DynamoDB** throttled requests
  (may be empty until CW emits the metric), latency p99, consumed capacity.

Dashboard variables: `$datasource`, `$cluster` (RC/MC target ids from EMF
reconciler heartbeat), `$action` (TA catalog name), `$profile` (break-glass
profile name).

## Lambda logs

Each ZOA Lambda function writes structured JSON logs to **CloudWatch Logs**. These
are the primary tool for debugging individual executions, reconciler ticks, GC runs,
Access session handling, and reaper ticks.

**Not the same as boundary Exec logs.** Interactive shell transcripts live under
**`/ecs/<cluster_id>/zoa-boundary/...`** (different log groups, different Insights
filters). See [boundary session logging](boundary/session-logging.md#viewing-session-logs-in-grafana-explorer).

### Log group naming

Terraform creates one log group per Lambda function (`terraform/modules/zoa-lambda`,
`terraform/modules/zoa-access` in **rosa-seaplane**):

| Lambda     | Deployed in                         | CloudWatch log group                   |
| ---------- | ----------------------------------- | -------------------------------------- |
| **API**    | Each target VPC (RC + each MC)      | `/aws/lambda/<cluster_id>-zoa-api`     |
| **Worker** | Each target VPC (RC + each MC)      | `/aws/lambda/<cluster_id>-zoa-worker`  |
| **Access** | **RC account only** (session plane) | `/aws/lambda/<regional_id>-zoa-access` |

- **`<cluster_id>`** — Seaplane target id for that VPC (`regional_id` on the RC stack,
  `management_id` on each MC stack), e.g. `regional`, `mc01`.
- **`<regional_id>`** — RC cluster id from `cluster_naming.rc_pattern` (same value as
  the RC `cluster_id` in typical layouts). Access is **one function per regional
  deployment**, not per MC.

**Example (deployment `us-east-1`, RC target `regional`):**

```
/aws/lambda/regional-zoa-access
/aws/lambda/regional-zoa-api
/aws/lambda/regional-zoa-worker
```

On an MC account, expect `/aws/lambda/<mc_id>-zoa-api` and `-zoa-worker` only (no
Access log group in that account).

### Viewing logs in Grafana Explorer

1. Open **Grafana → Explore**.
2. Select the **CloudWatch Logs** datasource for the **AWS account that owns the Lambda**:
   - RC Lambdas (api, worker, **access**) → regional cluster account datasource.
   - MC Lambdas (api, worker) → management cluster account datasource.
3. Switch to **CloudWatch Logs** mode (not Metrics).
4. **Search log groups** and type `/aws/lambda/` plus your cluster or regional id.
5. Select the function(s) you need (`-zoa-api`, `-zoa-worker`, and/or `-zoa-access` on RC).

CloudWatch Logs Insights examples:

```
fields @timestamp, @message
| sort @timestamp desc
| limit 50
```

```
# Errors only
fields @timestamp, @message
| filter @message like /error/i
| sort @timestamp desc
| limit 50
```

```
# Trace one execution id in worker/api logs
fields @timestamp, @message
| filter @message like /execution_id/
| sort @timestamp desc
```

Access Lambda logs cover session start/join, DynamoDB session rows, ECS `RunTask`, and
exec-attached registration — use the **`-zoa-access`** group on the RC account, not the
MC api/worker groups.

## E2E validation

The monitoring E2E suite (`test/e2e-monitoring/`) checks that metrics reach
Thanos and alerting rules are loaded. See
[e2e-testing.md](e2e-testing.md#monitoring-suite-details).
