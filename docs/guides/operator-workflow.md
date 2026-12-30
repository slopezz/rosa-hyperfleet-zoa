# ZOA Boundary — SRE access guide

End-to-end flow for audited access: laptop identity → discover deployments/targets → start a boundary session → work inside the container (**Trusted Actions**, optional **break-glass**, optional Claude) → disconnect Exec → terminate the session from the laptop. Session **terminal I/O** is recorded to CloudWatch (ECS Exec PTY); see [session logging](../boundary/session-logging.md).

## Prerequisites

1. **Kerberos ticket** — `kinit` with your Red Hat corporate principal (same as other Seaplane / ROSA internal tooling).
2. **Central account session** — Log into the **Central AWS account** for the environment (e.g. integration, stage) using **Red Hat SAML** (`rh-aws-saml-login` or your team’s wrapper). Your active credentials must be able to read SSM deployment parameters and assume the ZOA Access **invoker** role.
3. **`zoa` CLI** — Install from [CLI reference](../reference/cli-reference.md#install). Version should match or be compatible with the deployed Access Lambda.
4. **`session-manager-plugin`** — Required for `zoa session join` (ECS Exec).

Direct `kubectl` / `oc` against fleet clusters is **not** the production path; use boundary sessions and Trusted Actions.

## End-to-end SRE workflow

### 1. Corporate access and personal identity on the laptop

1. **Red Hat VPN** — reach internal tooling.
2. **`kinit`** — Kerberos ticket for your Red Hat principal.
3. **`rh-aws-saml-login`** (or team wrapper) — short-lived credentials in the environment’s **Central** AWS account with a **specific hub role** assigned by SAML.

You are **personally identified** on every ZOA call from the laptop: the CLI signs requests with **SigV4**, and the Access Lambda reads your identity from the **IAM authorizer** (`userArn` on the signed request). For the invoker role, the **STS session name** on that ARN is your username (e.g. `slopezma`). That value becomes **`operator`** on session rows and in audit.

### 2. Discover deployments (Central SSM)

```bash
zoa deployments
```

Reads **`/zoa/deployments/`** in the **Central account** (primary SSM region **`us-east-1`** today). No Access Lambda and no invoker assume yet—direct SSM from Central credentials.

Each **regional pipeline** registers its deployment when ZOA is provisioned. Entries are **removed when that regional deployment is destroyed**.

Optional discovery flags (pin SSM region, direct Access URL) are documented in [ZOA deployment discovery](deployments-discovery.md); you do not need them for the usual `deployments` → `targets` → `session start` flow.

### 3. Discover targets (Access Lambda + RC SSM)

```bash
zoa targets <deployment>
```

1. CLI **assumes the invoker role** for that deployment (ARN from Central SSM), with **your username as the STS session name**.
2. CLI calls the deployment’s **Access Lambda** Function URL (SigV4; caller ARN from IAM authorizer).
3. Access validates the caller is allowed to invoke the URL, then lists **targets** registered under **`/zoa/targets/<deployment>/`** in the **Regional Cluster (RC) account** Parameter Store.

Each parameter is one boundary-capable cluster: **RC** (`regional`) and **MC** (e.g. `mc01`). SSM layout: [Boundary architecture — Discovery](../boundary/architecture.md#discovery-ssm).

### 4. Start session, join Exec, and ownership

```bash
zoa session start <deployment> <target> --reason ROSAENG-1234
```

**Default:** Access **provisions the boundary task** on start; the CLI then performs a **hidden `session join`** and opens **ECS Exec** — you land in the shell without a separate join command. Use **`--no-connect`** (or `-o json`) to provision the task and print metadata without opening Exec.

**On `session start`, Access:**

- Re-validates **Central account + invoker role + operator** (same as other Access APIs).
- Requires **`reason`** in the JSON body (CLI: **`--reason ROSAENG-1234`** or **`--reason '#123456'`** for a PagerDuty incident). Stores it on the session row and Access audit.
- Creates a row in **`zoa-boundary-sessions`** (DynamoDB): `operator`, deployment, target, `reason`, deadline, etc.
- Starts an **ECS Fargate** boundary task in the target VPC with env metadata (`ZOA_SESSION_ID`, `ZOA_OPERATOR`, `ZOA_TARGET`, `ZOA_API_URL`, `ZOA_TARGET_TYPE`, **`ZOA_REASON`**, …).

**On join (automatic or `zoa session join <deployment>/<session-id>`):**

- Access checks **`session.operator`** matches **your** invoker identity (**403** if not).
- Returns **vended STS credentials** scoped to **`ecs:ExecuteCommand` on that task only** (plus SSM messages and Exec KMS) — not deployment-admin power on your laptop.
- CLI runs **session-manager-plugin** → interactive shell as user **`sre`** (`runuser -u sre -- /bin/bash -l`).

Only **you** (the session owner) can **join** or **terminate** that session. `zoa session list <deployment>` shows **your** sessions; `zoa session history <deployment>` is the **audit view across all operators**.

**Each `session start` creates a new session** (new UUID, new boundary task). That is intentional for parallel work and separate audit episodes. To reconnect to an existing shell, use **`zoa session join <deployment>/<session-id>`** — do not run **`start` again** unless you want another boundary. If **`start` fails** or times out, check **`session list`** before starting again so you do not leave duplicate tasks running.

```mermaid
sequenceDiagram
  participant SRE as Laptop SRE
  participant Central as Central SSM
  participant Invoker as Invoker role
  participant Access as Access Lambda RC
  participant RC as RC SSM targets
  participant DDB as boundary-sessions
  participant ECS as Boundary Fargate
  participant CW as CloudWatch Exec
  participant API as API Lambda VPC
  participant EKS as Target EKS

  Note over SRE,Central: Discover deployment no Lambda
  SRE->>Central: zoa deployments
  Central-->>SRE: access_url invoker_role_arn

  Note over SRE,Access: Discover targets
  SRE->>Invoker: AssumeRole session name = username
  SRE->>Access: zoa targets deployment SigV4 invoker
  Access->>RC: GetParametersByPath /zoa/targets/...
  Access-->>SRE: regional mc01 ...

  Note over SRE,ECS: Start session
  SRE->>Access: session start reason body
  Access->>DDB: Put sessionId operator signer_arn invoker
  Access->>ECS: ecs:RunTask in target VPC
  Access->>DDB: Update task_id task_arn
  Access-->>SRE: session id status

  Note over SRE,CW: Interactive shell
  SRE->>Access: session join ownership check
  Access-->>SRE: vended Exec-scoped STS
  SRE->>ECS: execute-command SSM WebSocket
  ECS->>CW: PTY transcript per exec session id

  Note over ECS,EKS: API plane TA or break-glass
  ECS->>API: zoa action run or breakglass SigV4 task role ARN
  API->>DDB: GetByTaskID task id GSI
  DDB-->>API: operator sessionId
  API->>EKS: TA impersonation or break-glass RBAC STS
  API->>DDB: execution audit and/or break-glass grant rows
  API-->>ECS: TA output or break-glass credential metadata
```

| Step                                  | Credential        | Human in audit                                                             |
| ------------------------------------- | ----------------- | -------------------------------------------------------------------------- |
| `zoa deployments`                     | Central hub role  | (SSM read only)                                                            |
| `zoa targets`, `session *`            | Invoker + SigV4   | Invoker session name → `operator`                                          |
| `session join`                        | Invoker           | Must match session `operator`                                              |
| ECS Exec                              | Vended exec creds | Same human; one task ARN                                                   |
| `zoa action run`                      | ECS **task role** | [Identity bridge](../platform/identity-bridge.md) (`task_id` → `operator`) |
| `zoa breakglass request` / `activate` | ECS **task role** | Same bridge → `operator` on grant rows + audit (`req_session_id`, …)       |

#### ECS Exec script (automation)

Use **`--exec-script '<bash script>'`** on **`zoa session start`** or **`zoa session join`** when you need Trusted Actions or shell checks **without** an interactive PTY on the laptop (PagerDuty runbooks, CI, Ansible). The CLI still calls Access **`session join`**, vends scoped Exec credentials, and runs **`session-manager-plugin`** in scripted (non-interactive) mode — the same audit path as interactive Exec (CloudWatch log stream per Exec session id; Access records **`exec_session_ids`**).

| Pattern                                                                                | When to use                                                                               |
| -------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| **`session start … --reason … --exec-script '…'`**                                     | One-shot: provision boundary task, run script, exit Exec. Preferred for automation.       |
| **`session start … --no-connect -o json`** then **`session join … --exec-script '…'`** | Need session metadata as JSON before Exec, or attach later from another step.             |
| **`session join … --exec-script '…'`**                                                 | Reconnect to an existing session and run a script (second operator visit, e2e reconnect). |

**Flag rules:**

- **`--exec-script`** cannot be used with **`-o json`** (stdout is the Exec PTY transcript, not session JSON).
- On **`session start`**, **`--exec-script`** cannot be used with **`--no-connect`** (exec-script requires Exec).
- **`--exec-script-timeout`** (default `10m`) caps wall-clock time for the exec-script session.
- **`--exec-script-max-output`** (default `16777216`, 16 MiB) caps how much Exec PTY output the CLI keeps in memory and prints on **stdout**. If the transcript exceeds the limit, stdout includes a `__ZOA_EXEC_SCRIPT_TRUNCATED:max=…` line, **stderr** warns, and the CLI exits with an error — the **full** transcript remains in CloudWatch. Prefer several smaller `--exec-script` runs over one huge script; raise the flag only when necessary.

After exec-script ends, the boundary **ECS task keeps running** until **`zoa session terminate`** (same as interactive **`exit`**). The CLI prints hints with **`zoa session join <deployment>/<id>`** and **`zoa session terminate …`**. For automation without `-o json`, read the compound id from stderr: the **`✓ deployment/id [target]`** line after start, or the **Re-join session:** hint after Exec ends.

```bash
# CI / automation (single command)
zoa session start us-east-1 regional --reason ROSAENG-1234 \
  --exec-script 'set -euo pipefail; zoa action run get_resource --resource nodes --reason ROSAENG-1234 -o json | jq -e ".status == \"succeeded\""'

# Provision metadata only, run script on a later step
SESSION_ID=$(zoa session start us-east-1 mc01 --reason ROSAENG-1234 --no-connect -o json | jq -r .session_id)
zoa session join "$SESSION_ID" --exec-script 'zoa action catalog | head -1'
```

Requires **`session-manager-plugin`** on the laptop PATH (same as interactive join).

### 5. Inside the boundary container

On first interactive login:

- **MOTD** (plain-text **message of the day** — Unicode ZOA banner, `Hello, <operator>`, session/deployment/target, pointers to docs). Implemented in `zoa-boundary-banner.sh`, shown once per Exec login via `15-zoa-motd.bashrc`.
- **Two-line prompt**: `sessionId:<deployment>/<uuid>` and `<operator>@zoa:<deployment>/<target>`.
- **`~/.claude/ZOA_SESSION.md`** — session facts written at task start.
- **`~/.claude/ZOA_ACTIONS.md`** — offline TA catalog (`zoa action catalog --offline`, filtered by RC vs MC).
- **`~/.claude/CLAUDE.md`** — Seaplane architecture, boundary rules, TA workflow, observability pointers, namespace conventions.

**Session limits (MOTD):** hard termination time (from session `deadline` in DynamoDB) and inactivity termination (no Exec terminal activity for the configured window — whichever comes first). **`exit`** only disconnects Exec; the task keeps running until **`zoa session terminate`**, Worker reaper (deadline, idle), or hard termination. Rows stuck in **`creating`** before you join are cleaned by the **stale creating** reaper (see [session reaper](../boundary/session-reaper.md)).

**Session reason:** after MOTD, login may prompt for a default reason (Enter to skip). **`reason TICKET`** (or the prompt) sets **`export ZOA_REASON`** and updates **`~/.claude/ZOA_SESSION.md`** for Claude. On rejoin, the shell reloads **`ZOA_REASON`** from that file. **`zoa action run`** uses **`--reason`** if set, else **`ZOA_REASON`**, else CLI error (API also rejects missing `reason`). Valid values: Jira issue `ROSAENG-1234` or PagerDuty incident `#123456`.

**Work:**

- **`zoa action run …`** — Trusted Actions (audited in DynamoDB). Output appears in the **same PTY** (Exec logs).
- **`zoa breakglass …`** — last-resort grants on the same **API** URL; human **`operator`** on each request comes from the **identity bridge**, not the shell env (see below).
- **Claude Code** — optional; uses the same shell context. Prefer driving changes through **`zoa action run`**; Claude output and approvals appear in the PTY transcript. Plain **`claude`** starts a new conversation; **`claude --resume`** (no args) opens a session list to continue a prior chat in the same ECS task (**`claude --continue`** for the latest). Details: [boundary container image — Claude Code](../boundary/container-image.md#claude-code-in-a-boundary-task) and **`~/.claude/CLAUDE.md`** in the image.

### 6. Leave the shell vs end the session

- **`exit` / Ctrl+D** — disconnects **ECS Exec only**. The **ECS task keeps running** until you terminate it or the Worker **reaper** fires (**deadline** or **idle** on active tasks).
- The shell prints **`==>` exit hints** (from `99-session-exit-reminder.bashrc`) on graceful `exit`. The **laptop `zoa` CLI** prints the same terminate/join hints when ECS Exec ends (including SSM inactivity disconnect).

From the **laptop**:

```bash
zoa session terminate <deployment>/<session-id>
```

Exec disconnect flushes the **PTY transcript** to CloudWatch (often within **1–2 minutes**). Each join gets its own stream: use **`exec_session_ids`** from `zoa session history -o json` (not the ZOA **`session_id`**) — see [session logging](../boundary/session-logging.md#find-the-exec-log-stream-not-the-zoa-session_id).

## Identity and SigV4

ZOA uses **IAM + SigV4** end to end. Every HTTPS call to a ZOA Function URL is signed; AWS **IAM auth on the URL** decides which principals may invoke at all. Lambda receives the authenticated principal as **`requestContext.authorizer.iam.userArn`** — that ARN is how Access and the API Lambda learn _who_ is calling. The CLI does not send identity in HTTP headers.

**Operator** (for sessions and audit) means your **human SRE username** (e.g. `slopezma`), derived from the **session name** on an assumed-role ARN:

`arn:aws:sts::ACCOUNT:assumed-role/ROLE_NAME/SESSION_NAME` → username = `SESSION_NAME` when you use the **invoker** role on the laptop.

Inside a boundary container the situation is different: many tasks share the **same ECS task role**. Attribution uses the **identity bridge** (below) — not shell env vars.

### Three credential layers (do not mix them)

| Layer            | Where           | AWS credentials                                                            | What it proves                                                                                             |
| ---------------- | --------------- | -------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------- |
| **1. Access**    | Laptop          | Central hub → **invoker** role                                             | You may call **session/target** APIs on the Access Function URL                                            |
| **2. ECS Exec**  | Laptop → shell  | **Vended** short-lived creds (exec-scoped role + tight **session policy**) | You may open **SSM/ECS Exec only on this one task**                                                        |
| **3. API plane** | Inside boundary | **ECS task role** (shared role per task definition)                        | You may call **`zoa action run`**, **break-glass**, and related routes on the per-VPC **API** Function URL |

```mermaid
flowchart TB
  subgraph laptop [Laptop]
    Hub[Central SAML role]
    Invoker[Access invoker role]
    ExecCreds[Scoped Exec credentials]
    Hub --> Invoker
    Invoker -->|"SigV4"| AccessLambda[Access Function URL]
    AccessLambda -->|"Vend on join"| ExecCreds
    ExecCreds --> Shell[ECS Exec shell]
  end
  subgraph boundary [Boundary Fargate task]
    TaskRole[ECS task role]
    Shell --> TaskRole
    TaskRole -->|"SigV4"| APILambda[API Function URL]
  end
  AccessLambda --> DDB[(Sessions DynamoDB)]
  APILambda --> DDB
```

### Laptop path (summary)

The numbered steps above are the canonical flow. In short: **Central SSM** for deployments → **invoker + Access** for targets and sessions → **vended exec creds** for one task only. Cross-account **RunTask / terminate** in the deployment account is performed by **Access** service roles — not by handing broad STS power to your laptop.

### Who can Exec into which ECS task?

Only an SRE who passes **both** checks:

1. **Ownership** — Access `session join` returns **403** if the invoker identity does not match the session’s stored **`operator`**.
2. **Scope** — Even with invoker, **ECS Exec** uses the **vended** credentials from join, not your invoker role. Those credentials are bound to **one task ARN**. Guessing another task’s ARN does not grant Exec.

Knowing a task id is **not** enough; you need a successful **join** as the session owner.

### Inside the boundary: API plane and the identity bridge

Boundary tasks share one **ECS task role** per target. Every **`zoa`** call on **`ZOA_API_URL`** — **`zoa action run`**, **`zoa breakglass request` / `activate`**, audit query, etc. — is signed with that role. SigV4 exposes the **ECS task id** as the STS session name, not your username. The API resolves the human **`operator`** (and ZOA **`session_id`**) via DynamoDB (**task id → session row → `operator`**). That same resolution stamps **TA executions**, **audit**, and **break-glass grant** rows. Shell env vars (`ZOA_OPERATOR`, etc.) are **UX only**; they are not audit truth.

| Where you run `zoa` | Function URL | Credentials | How **operator** is determined                    |
| ------------------- | ------------ | ----------- | ------------------------------------------------- |
| Laptop (Access)     | Access       | Invoker     | Invoker ARN session name                          |
| Laptop (Exec)       | ECS/SSM APIs | Vended exec | Same human; one task ARN                          |
| Boundary container  | API          | Task role   | [Identity bridge](../platform/identity-bridge.md) |
| Laptop (peer)       | Access       | Invoker     | Invoker ARN — `zoa breakglass approve             | reject`or`zoa action approve | reject` (no bridge) |

Full design: [Identity bridge](../platform/identity-bridge.md) (TA + break-glass + API audit). Control-plane split: [Boundary architecture](../boundary/architecture.md).

**Break-glass (shipped):** **`request`** and **`activate`** use the **task role** + identity bridge above. Stock **`kubectl`** / **`aws`** use **short-lived creds** only after **`zoa breakglass activate <id>`** (kube SA token or STS into profile-scoped IAM roles). Without an active grant, the shell has **no** kubeconfig and does not point **`aws`** at break-glass files — the ECS **task role** remains for **`zoa`** only. See [Break-glass](../break-glass/README.md) and [break-glass execution](../break-glass/execution.md).

## Discover deployments

```bash
zoa deployments
```

Central SSM only — see [#2 above](#2-discover-deployments-central-ssm). Failover and DR flags: [Deployment discovery](deployments-discovery.md). Column reference:

| Column           | Meaning                                                                        |
| ---------------- | ------------------------------------------------------------------------------ |
| **DEPLOYMENT**   | Name passed to `zoa session` and `zoa targets` (e.g. `us-east-1`, `eu-west-1`) |
| **ACCESS URL**   | ZOA Access Lambda Function URL                                                 |
| **INVOKER ROLE** | Role to assume before calling Access                                           |

## Discover targets

```bash
zoa targets <deployment>
# or: zoa targets -d <deployment>
```

Access + RC Parameter Store — see [#3 above](#3-discover-targets-access-lambda--rc-ssm). Use the **target id** from the `TARGET` column in `zoa session start`.

## Start and join a session

See [#4 above](#4-start-session-join-exec-and-ownership). Quick reference:

```bash
zoa session start <deployment> <target> --reason ROSAENG-1234
zoa session start <deployment> <target> --reason ROSAENG-1234 --no-connect
zoa session join <deployment>/<session-id>       # reconnect later
```

### Prompt and MOTD

On **ECS Exec login**, a plain-text **MOTD** prints once (Unicode **ZOA** banner, `Hello, <operator>`, session fields, and pointers to **`~/.claude/CLAUDE.md`**, **`ZOA_SESSION.md`**, **`ZOA_ACTIONS.md`**). Requires a UTF-8 terminal (standard for modern SSH/ECS Exec). The shell then uses a **two-line prompt**:

- Line 1: `sessionId:<deployment>/<uuid>` — copy this for `zoa session terminate`.
- Line 2: `<operator>@zoa:<deployment>/<target>` — who and where.

Session facts and **`ZOA_ACTIONS.md`** (rendered at task start via `zoa action catalog --offline -o markdown`, filtered by **`ZOA_TARGET_TYPE` / TYPE in `zoa targets`**) live under `/home/sre/.claude/` with **`CLAUDE.md`**. The embedded offline catalog is a hint; the **live API** is authoritative when connected (`zoa action catalog`, `zoa action describe` without `--offline`).

## Work inside the boundary

```bash
zoa action catalog
zoa action describe get_resource
zoa action run get_resource --resource pods -n openshift-ingress --reason ROSAENG-1234
```

**`--reason` is required** on every `zoa action run` (Jira issue or PagerDuty incident, e.g. `ROSAENG-1234`, `#123456`).

A hosted cluster's admin kubeconfig lives on the **management cluster**, in namespace `cluster-<uid>`. Start the session on that MC. The action reads the HostedCluster in that namespace and returns the secret named `<name>-admin-kubeconfig`. A custom API DNS secret named `<name>-custom-admin-kubeconfig` is left in place. `get_secret` refuses `cluster-*` namespaces and any secret whose name contains `kubeconfig`.

```bash
zoa describe get_hosted_kubeconfig
zoa action run get_hosted_kubeconfig --namespace cluster-<uid> --reason ROSAENG-1234
```

The command returns the secret as stored. The file is in the action output.

Read [Trusted Actions guide](../trusted-actions/authoring.md) for authoring; [CLAUDE.md](https://github.com/openshift-online/rosa-seaplane-zoa/blob/main/boundary/home-sre/.claude/CLAUDE.md) in the image explains Claude + TA rules.

**Break-glass (last resort):** prefer **`zoa action run`**. When no TA fits the operation, use break-glass once, then add a TA so the next incident does not need raw access. **`request`** / **`activate`** attribute **`operator`** through the same [identity bridge](../platform/identity-bridge.md) as **`zoa action run`**.

```bash
# 1) Check the registered Trusted Actions first
zoa action catalog
zoa action describe get_resource
zoa action describe delete_pod

# 2) Break-glass only when no TA in the catalog covers the operation
zoa breakglass catalog --scope kube
zoa breakglass describe kube_write
zoa breakglass request kube_write --reason ROSAENG-1234
zoa breakglass get <request-id> --wait-approval
# Waits for approval=approved|rejected or request window expired (stderr ✓/✗). Does not activate.

# 3) Laptop peer (while request still approval=pending)
zoa breakglass approve <deployment>/<request-id>

# 4) Activate in THIS boundary target (RC grant from RC session, MC grant from that MC)
zoa breakglass activate <request-id>
kubectl get pods -n kube-system
# PS1 shows [BG: kube=… grant~… cred~…] — see break-glass/README.md

# 5) Follow-up: ship a TA in pkg/actions — policy in break-glass/README.md
```

Full clocks, list/filter semantics, and errors: [break-glass/README.md](../break-glass/README.md), [CLI — break-glass](../reference/cli-reference.md#break-glass), [API errors](../reference/api-reference.md#break-glass-http-errors).

## End a session

See [#6 above](#6-leave-the-shell-vs-end-the-session). From the **laptop**:

```bash
zoa session list <deployment>      # your sessions (last 24h default)
zoa session get <deployment>/<session-id>
zoa session history <deployment>   # all operators (audit)
zoa session terminate <deployment>/<session-id>
```

Reaper rules (deadline, stale `creating`, idle): [Session reaper](../boundary/session-reaper.md).

## Terminate from inside the boundary?

**Not supported.** Session lifecycle belongs to **Access**; the boundary task role is scoped to **API** Lambda (TAs). Running `zoa session terminate` inside the container would require Access routes and task-role wiring we deliberately avoid. Use the **exit reminder**, the **prompt**, `session list`, and **laptop terminate** instead.

## Troubleshooting

| Symptom                       | Check                                                                                                                                                                                                                       |
| ----------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `deployments` empty           | Central credentials; SSM path `/zoa/deployments/`                                                                                                                                                                           |
| `session start` fails         | Invoker role trust; target exists in `zoa targets`                                                                                                                                                                          |
| Exec handshake fails          | `session-manager-plugin`; KMS/exec-scoped role (see [session logging](../boundary/session-logging.md))                                                                                                                      |
| `zoa action run` fails        | `ZOA_API_URL` in container; task role on API Function URL resource policy                                                                                                                                                   |
| Claude / Bedrock errors       | Bedrock model enabled in account; see rosa-seaplane `terraform/modules/bedrock` and ZOA boundary Bedrock IAM in `terraform/modules/zoa-lambda`                                                                              |
| Session transcript in Grafana | [Exec log stream](../boundary/session-logging.md#viewing-session-logs-in-grafana-explorer) — `exec_session_ids[]` → `@logStream = "ecs-execute-command-…"`; one stream per join; use **`zoa action history`** for TA detail |
