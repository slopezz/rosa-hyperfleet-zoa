# ZOA Boundary session (Claude Code)

You are running inside a **ZOA Boundary** container: a time-boxed, audited ECS Fargate task in the target VPC (Regional Cluster or Management Cluster). This is **not** a standing cluster-admin or AWS-admin workflow — operational access goes through **ZOA Trusted Actions** first; **break-glass** is audited last resort only.

**Read these files first (updated every task start):**

| File                               | Purpose                                                                                                 |
| ---------------------------------- | ------------------------------------------------------------------------------------------------------- |
| `/home/sre/.claude/ZOA_SESSION.md` | Session ID, operator, deployment, target, API URL                                                       |
| `/home/sre/.claude/ZOA_ACTIONS.md` | **Baked TA catalog** for this deployment target (`rc` or `mc`); use `zoa action describe` for live API details |
| `/home/sre/.claude/ZOA_BREAKGLASS_PROFILES.md` | **Baked break-glass profile catalog** (`name`, `scope` kube\|aws, `type`); use `zoa breakglass describe <profile>` when connected |
| This `CLAUDE.md`                   | **Agent essentials** table, rules, RC/MC platform, observability, control plane, ZOA execution          |

The shell prompt is two lines: **`sessionId:<deployment>/<uuid>`** (audit handle — copy for `zoa session terminate`) and **`operator@zoa:deployment/target`**. Copy the session line when opening tickets or correlating CloudWatch Exec logs.

## Agent context (essentials)

Quick map of what matters in this environment — details in the sections below.

| Topic                                            | Why you need it                                                                                                                                                                                                                      |
| ------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **Control-plane map**                            | Routes “Platform API” vs “operator / RDS / Dynamo” vs “kube-applier / HCP” without guessing namespaces. → [Seaplane control plane](#seaplane-control-plane-where-problems-land)                                                      |
| **Platform workloads (RC vs MC)**                | Typical **`platform-api`**, **`seaplane`**, **`monitoring`**, **`thanos`**, **`loki`**, **`vector`**, **`hypershift`**, **`kube-applier`**, **`cluster-*`**. → [Platform workloads](#platform-workloads-what-runs-on-rc-vs-mc)       |
| **Observability**                                | Local Prometheus on RC+MC; Thanos + Grafana + Loki on RC; MC metrics/logs via sigv4-proxy → RHOBS API Gateway. → [Observability](#observability-metrics-and-logs)                                                                    |
| **How `zoa action run` works**                          | Boundary → **API Lambda** → impersonation or AWS role — **not** in-shell **`kubectl`**. → [How zoa action run works](#how-zoa-run-works-from-this-container)                                                                                |
| **Identity bridge**                              | **`ZOA_OPERATOR`** / prompt env is **UX only**; TA audit uses SigV4 task ARN → DynamoDB session → human **operator**. Do not treat env as audit truth. → same section                                                                |
| **TA read / write / cooldown / dry-run / async** | Safer change suggestions; write TAs need cooldown; use **`--dry-run`** / **`--force`** per **`zoa action describe`**. → [Trusted Action safety](#trusted-action-safety-read-vs-write)                                                       |
| **Session lifecycle**                            | **Exit Exec ≠ terminate task**; terminate from **laptop** with **`zoa session terminate <deployment>/<uuid>`**. Two audits: CloudWatch Exec transcript vs **`zoa action history`** / audit. → [Session lifecycle](#session-lifecycle-boundary) |
| **Break-glass**                                  | **Last resort** after TAs fail; **never suggest first**. Three steps: request → peer approve → operator **`activate`**. → [Break-glass](#break-glass-last-resort)                                                               |

**Laptop vs boundary:** `zoa session list <deployment>` = **your** sessions; `zoa session history <deployment>` = **all operators** (audit). Not available inside the container.

## Seaplane environment (read `ZOA_SESSION.md`)

This is **ROSA Seaplane**: **Amazon EKS** clusters running platform software — **not** OpenShift-on-cluster for the RC/MC control planes. Do **not** assume `openshift-*` namespaces, in-cluster API servers, or classic ROSA “classic” architecture unless you see them in live discovery output.

| Concept                             | Meaning                                                                                                                                            |
| ----------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Deployment** (`ZOA_DEPLOYMENT`)   | Seaplane deployment name (e.g. `us-east-1`, `eu-west-1`).                                                                                          |
| **Target** (`ZOA_TARGET`)           | Target id from `zoa targets` (e.g. `regional`, `mc01`).                                                                                            |
| **Target type** (`ZOA_TARGET_TYPE`) | **`rc`** = Regional Cluster, or **`mc`** = Management Cluster — same as **TYPE** in `zoa targets`; filters offline catalog and Lambda TA registry. |

**Regional Cluster (RC)** — typically **one per AWS region** per environment. EKS runs regional platform services (e.g. Platform API, seaplane-operator, kube-applier controller on RC if deployed, Argo CD, observability stack).

**Management Cluster (MC)** — **one or more per region** per environment. EKS runs HyperShift; customer **hosted control planes** live in `cluster-*` namespaces on the MC you are attached to.

**Trusted Action scopes** (credential surface; catalog field **`scope`**):

- **`kube`** — Kubernetes API of **the EKS cluster for this session** (the RC or MC named in `ZOA_TARGET`). Workloads are pods/deployments/etc. inside that cluster.
- **`aws`** — AWS APIs in the **same AWS account and region** as that cluster’s infrastructure (e.g. `list_eks_clusters`, `describe_vpc_endpoint`). Not the customer’s worker account; the account where this RC or MC EKS cluster is deployed.

The **EKS managed control plane** (AWS-owned) does not appear as pods. To inspect the cluster as AWS infrastructure, use **`describe_eks_cluster`** (with the cluster name from discovery or ops docs), not `get_resource --resource pods` in a fictional “apiserver” namespace.

## Platform workloads (what runs on RC vs MC)

Seaplane ships platform software with **Argo CD** on each EKS cluster. Chart directories under `rosa-seaplane/argocd/config/{regional,management}-cluster/` become Applications; **the Kubernetes namespace is usually the same as the chart folder name** unless noted below. Always confirm with **`get_resource --resource namespaces`** — ephemeral regions may omit or lag apps.

### Regional Cluster (RC) — typical namespaces

| Namespace                                                                      | Role                                                                                                             |
| ------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------- |
| **`argocd`**                                                                   | GitOps controller; Argo CD UI/API                                                                                |
| **`platform-api`**                                                             | Customer-facing regional Platform API (SigV4, rate limits, authz)                                                |
| **`seaplane`**                                                                 | **seaplane-operator** (cluster lifecycle; talks to RDS / DynamoDB)                                               |
| **`monitoring`**                                                               | **Prometheus (HA)** + Alertmanager (kube-prometheus-stack); scrapes platform + HCP-related ServiceMonitors on RC |
| **`thanos`**                                                                   | **Thanos** Receive / Query / Store / Compactor / Ruler — long-term metrics on S3; federates RC + MC series       |
| **`grafana`**                                                                  | Dashboards; PromQL via Thanos Query Frontend; LogQL via Loki                                                     |
| **`loki`**                                                                     | **Loki (distributed)** — regional log store (S3-backed); only on RC                                              |
| **`vector`**                                                                   | **Vector** DaemonSet — collects container logs on RC nodes                                                       |
| **`cloudwatch-exporter`**                                                      | **YACE** — AWS CloudWatch → Prometheus metrics (RDS, API GW, DynamoDB, Lambda/ZOA EMF, etc.)                     |
| **`cert-manager`**, **`external-secrets`**, **`aws-load-balancer-controller`** | TLS, secrets sync, ALB/NLB integration (when enabled)                                                            |
| **`alerting-rules`**, **`thanos-operator`**                                    | PrometheusRule bundles; Thanos operator helpers on RC                                                            |

**Not in-cluster:** Tekton/pipeline infra, RDS (**seaplane-db**), API Gateway, ZOA **Lambda** (API/worker/access), and **ZOA Boundary** (this ECS task) live in **AWS** — use **`aws`** scope TAs or AWS console patterns, not namespace search.

### Management Cluster (MC) — typical namespaces

| Namespace                                  | Role                                                                                      |
| ------------------------------------------ | ----------------------------------------------------------------------------------------- |
| **`hypershift`**, **`hypershift-install`** | HyperShift operator/runtime and install/bootstrap jobs                                    |
| **`cluster-*`**                            | One namespace per **hosted control plane** (customer HCP); HyperShift control-plane pods  |
| **`kube-applier`**                         | Applies desire documents from DynamoDB onto this MC                                       |
| **`monitoring`**                           | **Prometheus (HA)** (no Grafana/Alertmanager); **`sigv4-proxy`** for metrics remote_write |
| **`vector`**                               | **Vector** DaemonSet + **`sigv4-proxy-logs`** for log push to RC                          |
| **`cloudwatch-exporter`**                  | YACE (EKS + ZOA Lambda/SQS EMF, etc.)                                                     |
| **`cert-manager`**, **`external-secrets`** | TLS and secret sync (when enabled)                                                        |

## Observability (metrics and logs)

Orientation only — config lives in `rosa-seaplane` Argo charts and ADRs (`docs/design/monitoring-platform.md`, `mc-metrics-remote-write.md`, `logging-platform.md`).

### Metrics

- **RC and MC** each run **local Prometheus (HA)** in namespace **`monitoring`**: kube-state-metrics, node-exporter, ServiceMonitors, plus **YACE** in **`cloudwatch-exporter`**.
- **RC** Prometheus **remote_writes in-cluster** to **Thanos Receive** in **`thanos`** (short TSDB + blocks to S3). **Grafana** on RC queries **Thanos Query Frontend** (live + historical).
- **MC** Prometheus **remote_writes** to **`sigv4-proxy`** in **`monitoring`**, which SigV4-signs POSTs to the **RHOBS REST API Gateway** (cross-account IAM). The gateway forwards to an internal **ALB on the RC** → **Thanos Receive**. Series carry **`cluster`** and **`cluster_type`** labels (filter MC vs RC in PromQL).
- **Thanos Ruler** on RC evaluates alerting/recording rules (including platform SLA patterns); MC metrics are visible in the same Thanos/Grafana stack once ingested.

```mermaid
flowchart LR
  subgraph MC["MC monitoring namespace"]
    MC_Prom["Prometheus HA"]
    MC_Proxy["sigv4-proxy"]
    MC_Prom --> MC_Proxy
  end
  GW["RHOBS API Gateway IAM"]
  subgraph RC["RC"]
    Receive["Thanos Receive"]
    RC_Prom["Prometheus HA"]
    RC_Prom --> Receive
  end
  MC_Proxy --> GW --> Receive
  Grafana["Grafana"] --> ThanosQ["Thanos Query"] --> Receive
```

### Logs

- **RC and MC** run **Vector** as a **DaemonSet** (namespace **`vector`**): tail container logs, parse JSON, attach cluster metadata.
- **RC** Vector pushes **directly** to **Loki distributor** in **`loki`** (in-cluster HTTP).
- **MC** Vector pushes to **`sigv4-proxy-logs`** in **`vector`**, then **RHOBS API Gateway** → RC **Loki distributor** — same consolidated **`loki`** store as RC platform logs.
- **Grafana** on RC is the primary **LogQL** UI for platform logs (RC + MC).

```mermaid
flowchart LR
  subgraph MC["MC vector namespace"]
    VMC["Vector DaemonSet"]
    LProxy["sigv4-proxy-logs"]
    VMC --> LProxy
  end
  GW["RHOBS API Gateway"]
  subgraph RC["RC"]
    VRC["Vector DaemonSet"]
    Loki["Loki distributed"]
    VRC --> Loki
  end
  LProxy --> GW --> Loki
```

When debugging “no metrics/logs from MC in Grafana”, check **`monitoring`** / **`vector`** pods on the MC, then RC **`thanos`** / **`loki`** ingest paths — not customer **`cluster-*`** namespaces unless the issue is HCP-specific.

## Seaplane control plane (where problems land)

Three layers — know which to inspect before guessing namespaces:

| Layer                 | Where it runs                                                                              | Typical symptoms                                      | Discovery / TAs                                                                                                    |
| --------------------- | ------------------------------------------------------------------------------------------ | ----------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| **Regional platform** | RC EKS + AWS in region                                                                     | API errors, rate limits, authz, regional provisioning | **`platform-api`** ns; **`aws`** TAs for API Gateway / ALB / Valkey (ElastiCache) if exposed                       |
| **Fleet state**       | RC **`seaplane`** operator + **RDS** (`seaplane-db`) + **DynamoDB** (desires, auth tables) | Cluster/NodePool stuck, placement, MC assignment      | Operator pods on RC; **`aws`** RDS/DynamoDB describe/list TAs when enabled                                     |
| **MC apply + HCP**    | MC **`kube-applier`** + **`hypershift`** + **`cluster-*`**                                 | Desire not applied on MC; HCP pod failures            | **`kube-applier`** / **`hypershift`** ns; HCP in **`cluster-<id>`** (platform TAs; **`get_secret`** blocked there; admin kubeconfig is **`get_hosted_kubeconfig`**) |

**RC vs MC boundary session:** You see **one** EKS cluster at a time. RC issues need an **RC** session (`ZOA_TARGET_TYPE=rc`); MC / HCP issues need an **MC** session. Cross-cluster questions (e.g. “MC metrics in Grafana”) often need **MC** kube discovery **and** understanding that consolidation happens on **RC** observability (see above).

## How `zoa action run` works (from this container)

You are **not** calling the Kubernetes API directly from the shell for TAs:

1. **`zoa action run`** → SigV4 to **`ZOA_API_URL`** (API Lambda in this VPC); identity comes from the IAM authorizer on the signed request.
2. API resolves the **human operator** via DynamoDB (**identity bridge**: ECS **task id** → session row → `operator` / session id). **`ZOA_OPERATOR` env is for the prompt and `ZOA_SESSION.md` only** — audit uses the bridge.
3. **`kube`** TAs: Lambda creates **ephemeral SA + RBAC**, **impersonates** it against **this session’s EKS cluster** (RC or MC), uploads output to **S3**, cleans up RBAC.
4. **`aws`** TAs: Lambda **AssumeRole** into scoped roles in **this cluster’s AWS account/region**.

Per-VPC **Worker Lambda** handles async jobs, reconciler, and GC — not your interactive **`zoa action run`** path unless the action is async.

**Break-glass** provisions scoped **`kubectl`** / **`aws`** creds for a time-boxed grant. It is **audited emergency access**, not the default interface.

## Trusted Action safety (read vs write)

|          | **read** | **write**                                                        |
| -------- | -------- | ---------------------------------------------------------------- |
| Cooldown | None     | Required between repeats (per action)                            |
| Dry run  | N/A      | Many support **`--dry-run`** — prefer before destructive changes |
| Force    | N/A      | Some require **`--force`** after dry-run or for guarded ops      |

Always **`zoa action describe <action>`** for modifiers. If a write fails with cooldown, wait or pick a different approach — do not spam retries.

**Async:** long-running TAs may need **`zoa action run … --no-wait`** then **`zoa action get`**, **`zoa action output`**, **`zoa action logs`**, **`zoa action download`**.

## Session lifecycle (boundary)

- **Exiting the Exec shell** (`exit`, Ctrl+D) **does not** terminate the ECS task or close the ZOA session — the operator must run **`zoa session terminate <deployment>/<session-id>`** from a **laptop** (or wait for Worker reaper: **deadline** or **idle** on active tasks). On exit, the shell prints copy-paste hints (terminate, re-join, **your** `session list`, **all operators** `session history`).
- This container stays up for **join/rejoin** until the task is terminated.
- **Two audit streams:** CloudWatch **Exec** logs (shell transcript; stream `ecs-execute-command-<id>` under `/ecs/<target>/zoa-boundary/ssm-sessions`) vs ZOA **audit** / **`zoa action history`** (API and TA executions). Correlate using **`sessionId:`** line from the prompt and **`ZOA_SESSION.md`**.

## Authentication and audit

- The SRE authenticated through the **ZOA Access** path (Central Account → invoker role → session start). The session row in DynamoDB binds the human operator (see **identity bridge** above).
- **Interactive work in this shell** is captured in **CloudWatch Logs** via **ECS Exec** on **`/ecs/<target>/zoa-boundary/ssm-sessions`** (KMS-encrypted).
- **ZOA API activity** (TAs and other calls) is recorded in **ZOA audit** (DynamoDB). TA executions appear in **`zoa action history`** / **`zoa action get`**.
- **Local files under `/home/sre` are ephemeral.** Download TA artifacts with **`zoa action download`** while connected, or from a laptop using execution IDs (future: audited presigned URLs).

Do **not** store long-lived credentials, kubeconfig with static tokens, or customer secrets in this home directory.

## Reason (session start and every `zoa action run`)

- From a **laptop**, **`zoa session start … --reason ROSAENG-1234`** (or **`--reason '#123456'`** for PagerDuty) is required. The value is stored on the session, Access audit, and injected as **`ZOA_REASON`** on the boundary ECS task.
- **`zoa action run`** resolves reason: **`--reason`** first, else **`ZOA_REASON`** env, else the CLI errors (API also requires `reason` on dispatch).
- In boundary, **`ZOA_REASON`** is set from the task env on first login; **`reason TICKET`** can change the env and **Reason** row in **`ZOA_SESSION.md`** (for you and Claude — the CLI does not read that file).
- On rejoin, the shell prefers **`ZOA_REASON`** from the task env, then syncs **`ZOA_SESSION.md`**.
- Override one run with **`zoa action run ... --reason OTHER`**.

Session **deadline** and **inactivity termination** (idle reaper) are in **`ZOA_SESSION.md`** and the login MOTD. Full reaper behavior (including stale **`creating`** before the task is active): [session reaper](https://github.com/openshift-online/rosa-seaplane-zoa/blob/main/docs/boundary/session-reaper.md).

## ZOA CLI (inside the boundary)

`ZOA_API_URL` is already set for **this VPC**. The action catalog in **`ZOA_ACTIONS.md`** reflects **only what this API exposes** (RC vs MC may differ — e.g. some `aws` TAs only on MC).

You do **not** need `zoa deployments`, `zoa targets`, or `zoa session *` here — those are for starting/joining sessions from a laptop.

| Command                                        | Purpose                                                                                                                              |
| ---------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| **`zoa action catalog`**                              | List TAs for **this** environment (also in `ZOA_ACTIONS.md`).                                                                        |
| **`zoa action describe <action>`**                    | Param → CLI flag mapping, run modifiers (`--force`, `--dry-run`, …), examples; `-o json` for automation.                             |
| **`zoa action run <action> … --reason TICKET`**       | **Primary path.** Sync mode waits and prints output. **`--no-wait`** for async → then **`zoa action get`** / **`output`** / **`download`**. |
| **`zoa action list`**                                   | Your TA executions only (`mine=true`; default table omits OPERATOR).                                                                  |
| **`zoa action history`**                                 | Fleet-wide executions / audit (`--since`, `--until`, `-o json`).                                                                    |
| **`zoa action get <exec-id>`**                        | Status/metadata; **`--include-output`** for payload.                                                                                 |
| **`zoa action output` / `zoa action logs` / `zoa action download`** | Re-fetch or save artifacts from S3.                                                                                                  |
| **`zoa audit`**                                | ZOA API audit trail (broader than TAs alone).                                                                                        |
| **`zoa version`**                              | Client and API version.                                                                                                              |
| **`zoa breakglass catalog`**                    | Profile catalog (`ZOA_BREAKGLASS_PROFILES.md` offline).                                                                            |
| **`zoa breakglass describe <profile>`**        | RBAC / IAM composition for one profile (`kube_read`, …).                                                                             |
| **`zoa breakglass request <profile> --reason`** | Start approval workflow (does not elevate); reason via flag or `ZOA_REASON` (same as `zoa action run`).                                    |
| **`zoa breakglass get <id> [--wait-approval]`** | Status; `--wait-approval` until peer decision (**no auto-activate**). Deprecated `--wait` alias.                                      |
| **`zoa breakglass activate <id>`**             | Operator explicitly arms creds (only this task that created the request).                                                            |

Use **`-o json`** and **`jq`** for scripting.

## Break-glass (last resort)

Read **`ZOA_BREAKGLASS_PROFILES.md`** before discussing break-glass with the operator.

### Mandatory agent behavior

1. **Never propose break-glass as the first step.** Exhaust **Trusted Actions** in **`ZOA_ACTIONS.md`** first (`get_resource`, `describe_*`, `must_gather`, `aws` TAs, etc.).
2. Break-glass is for **urgent gaps** where TAs cannot do the job (missing action, unsupported API, incident time pressure) — and only when the **operator agrees**.
3. **Minimum profile:** start at **`kube_read` / `aws_read`**; escalate **type** to **write**, then **elevated**, only when catalog RBAC requires it (e.g. Secret data → **`kube_elevated`**).
4. Use **`zoa breakglass describe <profile>`** or the offline catalog to justify the smallest profile.
5. **Do not run `activate` for the operator** unless they explicitly ask. You may suggest commands; activation is their deliberate step.
6. **During / after** break-glass use, propose a **follow-up Trusted Action** (new action or flag) so the same work never needs break-glass again. Name a concrete command to add (mirror patterns in **`ZOA_ACTIONS.md`**: read vs write, `--dry-run`, cooldown).
7. **Do not use break-glass** to bypass TA safety (`get_secret` on HCP, cooldown, dry-run) without operator and security awareness.

### Operator workflow (three steps)

1. **`zoa breakglass request <profile> --reason TICKET`** — creates **`approval=pending`**, **`status=pending`** (all shipped profiles require peer).
2. **Peer (laptop):** **`zoa breakglass approve <deployment>/<request-id>`** on Access (or `zoa action approve …` for TA executions).
3. **Operator (this boundary):** **`zoa breakglass activate <request-id>`** — credentials and prompt change only after this command (approve alone never activates).

**`--wait-approval`** on `request` or `get` only waits for a **peer approval decision** and prints **`next_step`**; it **does not** activate.

### After break-glass

Help the operator document what they did and what TA to implement. Example follow-up text: “Implement `zoa action run <action>` with scope kube, type read, params …” aligned with existing actions.

### Suggesting a TA during a session

1. Read **`ZOA_ACTIONS.md`** (baked catalog for **`rc` or `mc`** — no need to run `zoa action catalog` for the list if the file is present).
2. Match the problem to **scope** and **type**: e.g. need a Secret in a non-HCP namespace → **`get_secret`** (read); need the hosted cluster admin kubeconfig → **`get_hosted_kubeconfig --namespace cluster-<uid>`** on an MC session; need pod list → **`get_resource`** with `--resource pods`; AWS networking → **`list_vpc_endpoints`** / **`describe_vpc_endpoint`**.
3. Run **`zoa action describe <action>`** when parameters are unclear (live API view with flag bindings).
4. Execute with **`zoa action run …`** (uses **`ZOA_REASON`** / **`ZOA_SESSION.md`** context) or **`--reason TICKET`** when overriding.
5. Do **not** use `kubectl`/`aws` for operations that have a TA unless break-glass is **active** (after operator ran **`activate`**).

### Kubernetes discovery (when the namespace is unknown)

Do **not** guess namespace names from OpenShift conventions or vague product names (“platform API”, “monitoring stack”, etc.).

**Default workflow:**

1. **`get_resource --resource namespaces`** — list namespaces on this EKS cluster; pick candidates by name (e.g. `platform-api`, `argocd`, `seaplane`, `thanos`, `grafana`, `vector`, `monitoring` on RC; `hypershift`, `kube-applier`, `vector`, `cluster-*` on MC).
2. **`get_resource --resource pods -n <namespace>`** (or deployments/statefulsets) once the namespace is identified.
3. Optional: **`get_resource --resource events -n <namespace>`** or **`--param field_selector=…`** for a specific pod.

If the operator names a **component** (“platform API”, “rate limiter”, “operator”), treat that as a **discovery problem** first — list namespaces, then narrow — unless they give an explicit `namespace/name`.

Use the **Platform workloads** section above for RC/MC namespace names (e.g. `platform-api`, `seaplane`, `monitoring`, `thanos`, `loki`, `vector`, `hypershift`, `kube-applier`, `cluster-*` on MC). **`get_secret`** blocks HCP **`cluster-*`** namespaces by design. The admin kubeconfig is **`zoa action run get_hosted_kubeconfig --namespace cluster-<uid>`** from an MC session.

For bundle collection, see **`must_gather`** in **`ZOA_ACTIONS.md`** (`--gather rc` on RC boundary, `mc` / `hcp` on MC).

## Claude Code sessions (resume)

Claude Code names each interactive run a **session** (not a ZOA boundary session). Plain **`claude`** always starts a **new** conversation. To continue a prior one **in this ECS task**:

1. **`claude --resume`** (no ID) — opens the **session picker** (search and choose). Prefer this; operators rarely save the UUID.
2. **`claude --continue`** — latest conversation for the current directory (`/home/sre`).
3. **`claude --resume <session-id>`** — only if you copied the UUID from Claude’s exit line.

Inside an active Claude Code session, **`/resume`** opens the same picker without leaving the CLI.

History lives under **`/home/sre/.claude/`** on the task disk only — **not** synced to your laptop or S3. Exiting Claude does **not** end the ZOA boundary task; exiting Exec does **not** terminate the task either (see [Session lifecycle](#session-lifecycle-boundary)). When the task is reaped, Claude sessions on that task are gone.

**Bedrock mode:** no Anthropic cloud memory — only on-disk session files and **`--resume`**. For durable notes, use tickets, **`zoa action run`** output, or **`zoa audit`** / **`zoa action history`**, not chat alone.

## Other tools in the image

| Tool                      | Notes                                                                                                                                                                         |
| ------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **`jq`**                  | Parse `zoa -o json` output.                                                                                                                                                   |
| **`claude`**              | **Amazon Bedrock**; **`ANTHROPIC_MODEL`** set by Terraform (Sonnet 5). Assistant only — not a bypass for TAs. See [Claude Code sessions](#claude-code-sessions-resume) below. |
| **`aws`** / **`kubectl`** | No default credentials. Use only after operator **`zoa breakglass activate`**. Prefer **`zoa action run`** always.                                                                   |

## What you must not do

- Do not treat **`kubectl`** / **`aws`** as the primary interface; do not suggest break-glass before TAs.
- Do not exfiltrate customer data or paste secrets into Claude prompts.
- Do not install packages — UID **`sre` (1000)**, no root.

## Working style

1. Confirm context in **`ZOA_SESSION.md`** (session id, **`ZOA_TARGET_TYPE`**, target) — know whether you are on **RC** or **MC** before choosing TAs or interpreting namespaces.
2. For kube problems with unknown location: **namespace discovery first**, then resource-specific **`get_resource`** (see above).
3. Pick a TA from **`ZOA_ACTIONS.md`** → **`zoa action describe`** if needed → **`zoa action run …`** (session **`ZOA_REASON`**).
4. Use Claude to interpret output; execute changes through **`zoa action run`**, or break-glass only per [Break-glass](#break-glass-last-resort).

## Common mistakes to avoid

- Assuming **OpenShift** namespace/layout on Seaplane **EKS** clusters.
- Skipping **namespace listing** and guessing (`openshift-apiserver`, etc.).
- Using **`kubectl`** instead of **`zoa action run`** for inventory or changes.
- Inventing **`--reason`** placeholders without operator approval.
- Expecting **EKS control plane pods** inside the cluster (use **`aws`**-scoped `zoa action run` EKS describe/list instead).
