# CLI Reference

The `zoa` CLI communicates with ZOA via SigV4-signed HTTPS (Access Lambda for sessions and discovery, API Lambda for Trusted Actions inside the boundary).

## Table of contents

- [Design philosophy](#design-philosophy)
  - [Output formats (`-o`)](#output-formats--o)
- [Install](#install)
- [Configuration](#configuration)
  - [Environment variables and precedence](#environment-variables-and-precedence)
  - [Global flags](#global-flags)
- [Commands](#commands)
- [Examples](#examples)
  - [Sessions](#session-examples)
  - [Trusted Actions](#trusted-action-examples)
  - [Break-glass](#break-glass-examples)
- [Special actions](#special-actions)
  - [Seaplane DB](#seaplane-db-actions)
- [Command flags reference](#command-flags-reference)
  - [Boundary sessions](#boundary-sessions-access-lambda)
  - [Laptop approval](#laptop-approval-access-lambda)
  - [Trusted Actions](#trusted-actions-api-lambda)
  - [Break-glass](#break-glass-api-lambda)
- [Time formats](#time-formats)
- [Shell completion](#shell-completion)

## Design philosophy

The CLI is deliberately built around **SRE muscle memory** — the patterns and conventions that operators have internalized from years of daily use of `kubectl`, `aws-cli`, and `oc`. This means:

- **Familiar flags**: `-n` for namespace, `-o json` for machine output, `-A` for all-namespaces, `-v` for verbose — no learning curve
- **Composable output**: table by default (human). For `zoa action run`, piping to `jq` usually needs **`-v`** (full objects). With **`-o json`**, stdout is the execution envelope — use `jq '.output[]…'`; without **`-o json`**, stdout is TA output only (`jq '.[]…'`). See [Output formats (`-o`)](#output-formats--o) for list/get commands.

### Output formats (`-o`)

| Format                    | Role                                                                                                                                                                                              |
| ------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `table` (default), `wide` | Human columns with **uppercase headers** (`CREATED`, `SESSION ID`, `GRANT_EXPIRES`, …). Labels are chosen for terminals; they are not always identical spellings to JSON keys.                    |
| `json`                    | **HTTP/API field names** — mostly **snake_case** on ZOA JSON (`session_id`, `request_id`, `grant_expires_at`). Use for `jq` and scripts. Applies to `session`, `action`, `breakglass`, `audit`, … |

`zoa breakglass get` without `-o json` prints the same uppercase `KEY: value` lines as other human `get` output.

- **Subcommand structure**: verb-first (`run`, `get`, `describe`, `logs`) mirrors kubectl's mental model
- **Predictable behavior**: `--dry-run` previews, `--force` overrides safety; **`--wait-approval`** blocks until a **peer decision** (approve/reject/expired); **`--wait`** blocks until **execution** finishes (async/reconnect — not during the approval phase)
- **Shell completion**: full zsh/bash/fish completion so discoverability is instant
- **Zero configuration**: inherit AWS credentials from the environment (same as aws-cli), single env var for endpoint

The goal: an SRE who has never seen ZOA should be productive within 30 seconds of reading `zoa --help`.

## Install

Download a pinned GitHub Release binary and verify the checksum.

Linux x86_64:

```bash
VERSION=v0.3.0  # see https://github.com/openshift-online/rosa-seaplane-zoa/releases
curl -fsSL -O "https://github.com/openshift-online/rosa-seaplane-zoa/releases/download/${VERSION}/zoa-linux-amd64"
curl -fsSL -O "https://github.com/openshift-online/rosa-seaplane-zoa/releases/download/${VERSION}/SHA256SUMS"
sha256sum -c SHA256SUMS --ignore-missing
chmod +x zoa-linux-amd64
sudo mv zoa-linux-amd64 /usr/local/bin/zoa
zoa version
```

Other platforms — replace the binary name in the commands above:

| OS / Arch           | Binary             |
| ------------------- | ------------------ |
| Linux x86_64        | `zoa-linux-amd64`  |
| Linux ARM64         | `zoa-linux-arm64`  |
| macOS Intel         | `zoa-darwin-amd64` |
| macOS Apple Silicon | `zoa-darwin-arm64` |

On macOS, `sha256sum` is not installed by default. Use the built-in equivalent:

```bash
shasum -a 256 -c SHA256SUMS --ignore-missing
```

### Development builds

If you work on this repo, use `make build` (or `make install`). These inject
full version metadata via ldflags, so `zoa version` reports the exact commit
and build date — useful for debugging which build is deployed.

## Configuration

The CLI talks to **two different Lambdas** depending on the command. No manual URL configuration is needed for normal use.

### Laptop (sessions, discovery)

```bash
# No env vars needed — autodiscovery via SSM
zoa deployments                    # reads /zoa/deployments/* from Central SSM
zoa targets us-east-1              # resolves Access Lambda URL from SSM
zoa session start us-east-1 regional --reason ROSAENG-1234
```

Use your normal **Jump/Central** AWS login (same default credential chain as `aws` CLI). ZOA reads `/zoa/deployments/<name>` from **Central account SSM** (default: **`us-east-1`**, then **`eu-west-1`** if the first read fails; no `[default] region` or `AWS_REGION` required for discovery). It assumes the Access **invoker** role and calls the Access Lambda. **Target** metadata (`/zoa/targets/...`) is read by that Lambda in the deployment’s AWS region (RC account), not from your laptop. ECS Exec uses **scoped credentials** returned on `session join` — not deployment-account admin roles.

### Boundary (API Lambda)

```bash
# ZOA_API_URL is pre-set by the ECS task definition — no manual config
zoa action run get_resource --reason ROSAENG-1234 --resource pods
```

Inside the boundary, **`ZOA_API_URL`** is the **API Lambda** Function URL in the target VPC. **Trusted Actions** (`zoa action …`) and **break-glass** (`zoa breakglass …`) both call that endpoint via the ECS task role (SigV4). **`ZOA_TARGET_TYPE`** (`rc` or `mc`) is set at `RunTask` for offline catalogs; the API Lambda is already scoped to this cluster. Operators do not set API URL or target type by hand. Break-glass command reference: [Break-glass](#break-glass).

### Deployment discovery (usually no flags)

Normal use: **`zoa deployments`**, **`zoa targets <deployment>`**, **`zoa session …`** with **no** discovery flags. The CLI loads deployment metadata from Central SSM with **automatic failover**: **`us-east-1` first**, then **`eu-west-1`** if the first read errors.

To use **one** Central region only (no failover), add **`--deployments-region <aws-region>`** on `deployments`, `targets`, and `session`. **`--access-url`** + **`--invoker-role-arn`** on `targets` and `session` only skip Central deployment SSM autodiscovery (URL and ARN required in advance). See [ZOA deployment discovery](guides/deployments-discovery.md).

### Manual override (API Lambda — Trusted Actions only)

```bash
export ZOA_API_URL="https://<id>.lambda-url.<region>.on.aws"
```

Do **not** use `ZOA_API_URL` for session discovery—that is the **API** plane inside the boundary.

**Identity (invoker vs Exec vs task role, identity bridge):** see [Operator workflow — Identity and SigV4](guides/operator-workflow.md#identity-and-sigv4).

### Environment variables and precedence

**Rule:** when a command exposes a **flag** for the same setting, an explicit flag **wins** over the environment variable. Env vars are defaults (especially in the boundary task); flags are overrides.

| Variable              | Purpose                                                                                    | CLI flag        | Commands                                                                                |
| --------------------- | ------------------------------------------------------------------------------------------ | --------------- | --------------------------------------------------------------------------------------- |
| `ZOA_API_URL`         | API Lambda Function URL (which **target VPC / EKS cluster** TAs run against)               | `--api-url`     | Boundary: `zoa action …`, `zoa breakglass …`, `zoa audit`                               |
| `ZOA_DEPLOYMENT_NAME` | Deployment name for **laptop Access** (from `zoa deployments`)                             | `--deployment`  | Laptop: `zoa action` / `zoa breakglass` **list**, **history**, **approve** / **reject** |
| `AWS_REGION`          | Region for SigV4 / custom endpoints                                                        | `--region`      | All commands that call AWS or the API                                                   |
| `ZOA_REASON`          | Default Jira/PD reason for the session                                                     | `--reason`      | `zoa action run`, `zoa session start`                                                   |
| `ZOA_TARGET_TYPE`     | `rc` or `mc` for **offline** TA catalog filter (same meaning as **TYPE** in `zoa targets`) | `--target-type` | `zoa action catalog` / `zoa action describe` with `--offline`                           |

**Not env-backed (flags only):** TA **parameters** on `zoa action run` (`-n`, `-A`, `--resource`, `--param`, …) — there is no `ZOA_NAMESPACE`-style env; use flags or `--param`.

**Boundary-only context (set by Access on the ECS task, not run flags):** `ZOA_TARGET`, `ZOA_DEPLOYMENT`, `ZOA_SESSION_ID`, `ZOA_OPERATOR`, `ZOA_SESSION_DEADLINE`, `ZOA_SESSION_IDLE_TIMEOUT_SECONDS`, etc. These label the session in the shell and in `~/.claude/ZOA_SESSION.md`; they do **not** replace `zoa action run` parameter flags. Worker **`SESSION_*`** reaper tuning is not set on the boundary task — see [session reaper](boundary/session-reaper.md). **Which cluster a TA hits** is always the API behind **`ZOA_API_URL`** (one Lambda per target VPC).

**Reason resolution** (same for `zoa action run` and `zoa session start`): `--reason` → `ZOA_REASON` → error if still empty. On the boundary, `ZOA_REASON` is usually set from the session ticket at task start; use `zoa action run … --reason TICKET` only for a one-off override.

**Offline catalog:** `--target-type` → `ZOA_TARGET_TYPE` → error if still unset (on a laptop with `--offline`, pass `--target-type` unless env is set). Same flags apply to **`zoa action catalog`** and **`zoa breakglass catalog`** with `--offline`.

### Global flags

These apply to **every** subcommand (`session`, `action`, `breakglass`, `audit`, …). When a flag and an env var set the same value, the **flag wins** (see [Environment variables and precedence](#environment-variables-and-precedence) for `ZOA_API_URL`, `AWS_REGION`, `ZOA_REASON`, and `ZOA_TARGET_TYPE`).

| Flag                   | Short | Env var               | Description                                                                                                                     |
| ---------------------- | ----- | --------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| `--api-url`            |       | `ZOA_API_URL`         | **API** Lambda URL (boundary Trusted Actions). Not used for session/discovery.                                                  |
| `--deployment`         |       | `ZOA_DEPLOYMENT_NAME` | Laptop **Access** routing (`action` / `breakglass` list, history, approve). Optional inside boundary when `ZOA_API_URL` is set. |
| `--deployments-region` |       | _(none)_              | Central SSM region for `/zoa/deployments` (`deployments`, `targets`, `session`; default: failover `us-east-1` → `eu-west-1`).   |
| `--access-url`         |       | _(none)_              | Direct Access URL (`targets`, `session` only); requires `--invoker-role-arn`; skips Central deployment SSM autodiscovery.       |
| `--invoker-role-arn`   |       | _(none)_              | Direct Access invoker role (`targets`, `session` only); requires `--access-url`.                                                |
| `--output`             | `-o`  |                       | `table` (default), `wide`, or `json`                                                                                            |
| `--region`             |       | `AWS_REGION`          | AWS region for SigV4 and custom endpoints                                                                                       |
| `--help`               | `-h`  |                       | Help for the current command                                                                                                    |

## Commands

### Discovery (laptop — Access Lambda via SSM autodiscovery)

| Command                | Description                                                                                                                                                                                      |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `deployments`          | List deployments from Central SSM (default: environment, deployment, region, Access URL, invoker; `-o wide` adds account ID; `-o json` includes `environment` per item beside `deployment_name`) |
| `targets <deployment>` | List targets (RC + MC) for a deployment (default: environment, target, region, type, status; `-o wide` / `-o json` includes `environment` at list root plus VPC, subnets, ECS, API URL, etc.)    |

### Boundary sessions (laptop — Access Lambda)

| Command                                     | Description                                                                                                                                 |
| ------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| `session start <deployment> <target>`       | Start a boundary session (default: interactive ECS Exec; `--no-connect` or `-o json` for metadata only; **`--exec-script`** for automation) |
| `session join <deployment/session-id>`      | Join an existing session via ECS Exec (**`--exec-script`** for non-interactive script)                                                      |
| `session terminate <deployment/session-id>` | Terminate a session (stops ECS task if running)                                                                                             |
| `session list <deployment>`                 | List your sessions (last 24h by default)                                                                                                    |
| `session get <deployment/session-id>`       | Get one session by compound ID                                                                                                              |
| `session history <deployment>`              | Session history across all operators (audit view)                                                                                           |

**Session start:** Access runs the boundary task on start; default CLI flow then joins and opens ECS Exec. **`--no-connect`** (or **`-o json`**) provisions the task and prints session metadata without Exec. **`--exec-script`** provisions, joins, runs a script via Exec, and exits — same audit path as interactive join (see exec-script paragraph below). Use **`zoa session join`** to attach later when you used **`--no-connect`**.

**ECS Exec script (`--exec-script` on `session start` or `session join`):** run a bash script inside the boundary **without** opening an interactive shell on the laptop. The CLI still uses ECS Exec + `session-manager-plugin` (new **exec session id** and CloudWatch stream per run). **Stdout** is the **full Exec PTY transcript** (MOTD, prompts, script output — see [session logging](boundary/session-logging.md)), truncated on the laptop if it exceeds **`--exec-script-max-output`** (default 16 MiB; marker line `__ZOA_EXEC_SCRIPT_TRUNCATED:max=…`; full transcript in CloudWatch); **stderr** carries progress (`✓ deployment/id [target]`, post-Exec hints). Incompatible with **`-o json`**; on **`session start`**, also incompatible with **`--no-connect`**. See [Operator workflow — exec-script](guides/operator-workflow.md#ecs-exec-script-automation).

**Access control (server-side):** the Access Lambda binds each session to the **operator** from your SigV4 identity (IAM role session name). **`session join`** and **`session terminate`** return **403** if you are not the owner. **`session list`** sends **`mine=true`** so you only see your own sessions. **`session history`** lists **all operators** for audit/situational awareness (audited). You cannot join someone else's boundary shell even if you know their session id; Exec credentials are vended only after an ownership check. See [Operator workflow — ownership](guides/operator-workflow.md#4-start-session-join-exec-and-ownership) and [Access API — sessions](reference/api-reference.md#get-apiv0sessions).

### Laptop — peer queue and approval (Access Lambda)

Resolves the same way as **`zoa session list|history <deployment>`**: Central SSM `/zoa/deployments/<name>` → Access Function URL + invoker role. **Not** used inside a boundary when **`ZOA_API_URL`** is set (API Lambda instead).

| Command                                        | Description                                                                                               |
| ---------------------------------------------- | --------------------------------------------------------------------------------------------------------- |
| `action history [deployment]`                  | Fleet-wide TA rows (audited). On laptop, pass **deployment** (or `--deployment` / `ZOA_DEPLOYMENT_NAME`). |
| `action list [deployment]`                     | Your TA rows only (`mine=true`; not audited). Useful while waiting for peer approve outside boundary.     |
| `action approve <deployment>/<execution-id>`   | Approve pending TA                                                                                        |
| `action reject <deployment>/<execution-id>`    | Reject pending TA                                                                                         |
| `breakglass history [deployment]`              | Fleet-wide break-glass requests (audited)                                                                 |
| `breakglass list [deployment]`                 | Your break-glass requests only                                                                            |
| `breakglass approve <deployment>/<request-id>` | Approve pending break-glass                                                                               |
| `breakglass reject <deployment>/<request-id>`  | Reject pending break-glass                                                                                |

**Access on laptop** exposes **list/history** only (table fields from the API). There is **no** `action get` / `output` / `download` on Access — peers review the queue without execution artifacts.

Approve/reject use an empty HTTP body (no comment flags).

### Trusted Actions (boundary — API Lambda via `ZOA_API_URL`)

Parent command: **`zoa action`**.

| Command                       | Description                                                                      |
| ----------------------------- | -------------------------------------------------------------------------------- |
| `action catalog`              | List available Trusted Actions (`--offline`, filters)                            |
| `action describe <action>`    | Show TA details (params, scope, timeout)                                         |
| `action run <action>`         | Create/run a TA (catalog name)                                                   |
| `action run <execution-id>`   | Dispatch an approved peer-gated execution (boundary)                             |
| `action list [deployment]`    | Your executions (`mine=true`; not audited). Omitted **deployment** in boundary.  |
| `action history [deployment]` | Fleet-wide executions (audited). Laptop: pass deployment for Access.             |
| `action get <id>`             | Get execution details                                                            |
| `action output <id>`          | Show execution output                                                            |
| `action logs <id>`            | Show execution logs                                                              |
| `action download <id>`        | Download output to a local file                                                  |
| `action approve <id>`         | Peer approve (`<deployment>/<uuid>` on laptop Access; bare `<uuid>` in boundary) |
| `action reject <id>`          | Peer reject (same id forms as approve)                                           |

<a id="break-glass"></a>

### Break-glass (boundary — API Lambda via `ZOA_API_URL`)

Prefer **`zoa action run`** first. Break-glass is for operations no TA covers yet; every use should drive a follow-up TA ([break-glass/README.md](break-glass/README.md)).

| Command                                          | Description                                                                                                                                                         |
| ------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `breakglass catalog [--offline]`                 | List profiles (`--scope`, `--type`; `--offline` = embedded catalog)                                                                                                 |
| `breakglass describe <profile>`                  | Profile details (RBAC / IAM notes; like `zoa action describe <action>`)                                                                                             |
| `breakglass request <profile> --reason <ticket>` | Create request (`ZOA_REASON` default); shipped profiles start **`approval=pending`** until peer approve                                                             |
| `breakglass list [deployment]`                   | Your requests (`mine=true`; not audited). Laptop: optional **deployment** for Access. Default = **all targets** (RC+MC); **`-t` / `--target`** to narrow.           |
| `breakglass history [deployment]`                | All operators (audited); same filters as `list` plus `--operator`. Laptop: deployment for Access.                                                                   |
| `breakglass get <request-id>`                    | Human metadata on stdout; **`--wait-approval`** polls peer decision (no activate). **`-o json`** → API snake_case                                                   |
| `breakglass activate <request-id>`               | Write creds under `~/.config/zoa/breakglass/`; re-run same id to refresh before cred TTL. Errors: [HTTP matrix](reference/api-reference.md#break-glass-http-errors) |

<a id="audit"></a>

### Audit (boundary — API Lambda via `ZOA_API_URL`)

Fleet-wide audit log across Trusted Actions, sessions, break-glass, and meta API reads. Top-level command — **not** under `zoa action`.

| Command         | Description                                                                                    |
| --------------- | ---------------------------------------------------------------------------------------------- |
| `audit [flags]` | Query audit entries (default `--since 24h`; filter by `--action`, `--operator`, `--target`, …) |

See [audit flags](#audit-flags) below.

### Offline catalog

**Trusted Actions** and **break-glass profiles** ship registries inside the `zoa` binary. **`--offline`** reads that embedded catalog (no API call). Target type is resolved **`--target-type` → `ZOA_TARGET_TYPE` → error** (same for both pillars). On the boundary, `ZOA_TARGET_TYPE` is set at `RunTask`; entrypoint also writes markdown to `~/.claude/ZOA_ACTIONS.md` and `~/.claude/ZOA_BREAKGLASS_PROFILES.md` ([boundary/catalog](../../boundary/catalog/README.md)).

```bash
# Trusted Actions — offline (laptop: pass --target-type rc|mc if env unset)
zoa action catalog --offline --target-type rc
zoa action catalog --offline -o markdown
zoa action describe get_resource --offline --target-type rc

# Break-glass profiles — same offline rules
zoa breakglass catalog --offline
zoa breakglass catalog --offline -o markdown
zoa breakglass describe kube_read --offline
```

Break-glass `catalog` / `describe` also enter offline mode when **`ZOA_API_URL` is empty** (same pattern as using `--offline` explicitly).

The **live API** (`zoa action catalog`, `zoa breakglass catalog` without `--offline`) is authoritative when the boundary is connected — offline output is for disconnected use, agents, and task-start markdown.

### General

| Command      | Description                       |
| ------------ | --------------------------------- |
| `version`    | Print client and server version   |
| `completion` | Generate shell completion scripts |

## Examples

### Session examples

```bash
# Discover deployments and targets
zoa deployments
zoa targets us-east-1

# Start a boundary session (opens ECS Exec shell)
zoa session start us-east-1 regional --reason ROSAENG-1234

# Start without connecting (metadata only, attach later)
zoa session start us-east-1 mc01 --reason ROSAENG-1234 --no-connect

# List your sessions
zoa session list us-east-1
zoa session list us-east-1 --status active
zoa session list us-east-1 -t regional

# Get one session
zoa session get us-east-1/1989937d-0889-485d-b64e-facee9e0150d
zoa session get us-east-1/1989937d-0889-485d-b64e-facee9e0150d -o json

# Re-join an existing session
zoa session join us-east-1/1989937d-0889-485d-b64e-facee9e0150d

# One-shot automation: provision, join, and run a script (no interactive shell)
zoa session start us-east-1 regional --reason ROSAENG-1234 --exec-script 'zoa action catalog | head -1'

# Attach later and run a script on an existing session
zoa session join us-east-1/1989937d-0889-485d-b64e-facee9e0150d --exec-script 'test -f /home/sre/.claude/ZOA_SESSION.md'

# Terminate a session
zoa session terminate us-east-1/1989937d-0889-485d-b64e-facee9e0150d

# View session history across all operators
zoa session history us-east-1
zoa session history us-east-1 --operator slopezma --since 7d
zoa session history us-east-1 --status terminated --since 7d
zoa session history us-east-1 -o json
```

DR flags (`--deployments-region`, `--access-url`, `--invoker-role-arn`): see [ZOA deployment discovery](guides/deployments-discovery.md).

### Trusted Action examples

```bash
# Discover
zoa action catalog
zoa action describe get_resource

# Read resources (sync, default)
zoa action run get_resource --reason ROSAENG-1234 --namespace kube-system --resource pods
zoa action run get_resource --reason ROSAENG-1234 --resource nodes
zoa action run get_resource --reason ROSAENG-1234 --namespace cert-manager --resource deployments

# Read with verbose output (full API objects)
zoa action run get_resource --reason ROSAENG-1234 --resource pods -A --verbose

# AWS API reads
zoa action run list_eks_clusters --reason ROSAENG-1234
zoa action run describe_eks_cluster --reason ROSAENG-1234 --name my-cluster

# Write actions (have cooldown)
zoa action run delete_pod --reason ROSAENG-1234 --namespace grafana --name grafana-abc123
zoa action run rollout_restart --reason ROSAENG-1234 --namespace cert-manager --resource deployment --name cert-manager

# Dry-run a write action (executes the read preview)
zoa action run delete_pod --reason ROSAENG-1234 --namespace grafana --name grafana-abc123 --dry-run

# Force (bypass cooldown)
zoa action run delete_pod --reason ROSAENG-1234 --namespace grafana --name grafana-abc123 --force

# Async execution (for longer-running operations)
zoa action run get_resource --reason ROSAENG-1234 --namespace kube-system --resource pods --async
zoa action run get_resource --reason ROSAENG-1234 --namespace kube-system --resource pods --async --wait

# View results
zoa action list us-east-1 --since 7d --approval pending   # laptop: your rows waiting for peer
zoa action history us-east-1 --approval pending          # laptop: peer queue (Access)
zoa action list --since 7d --status failed              # boundary: omit deployment
zoa action history -o wide --since 7d                   # boundary: fleet audit view
zoa action history --since 2026-08-20 --until 2026-08-25
zoa action get <exec-id> --include-output
zoa action output <exec-id>
zoa action logs <exec-id>
zoa action download <exec-id>
zoa action download <exec-id> -f /tmp/output.json

# JSON output (for piping)
zoa action history -o json
zoa action get <exec-id> -o json
# Execution JSON includes session_id only after a boundary-task identity bridge hit; direct zoa action run from an allowed invoker omits it.

# Audit (unified trail: TA runs, session_*, and API meta reads)
zoa audit --limit 20
zoa audit --since 7d --target my-cluster
zoa audit --action get_db_resource
zoa audit --action runs_list
zoa audit --action audit_query
zoa audit --since 2026-08-01 --until 2026-08-15
```

### Break-glass examples

```bash
# Last resort after checking the catalog (same boundary session as the incident)
zoa action catalog
zoa action describe get_resource
# If no registered TA covers the operation, use break-glass (see break-glass/README.md).

zoa breakglass catalog
zoa breakglass describe kube_write
zoa breakglass request kube_write --reason ROSAENG-1234
zoa breakglass get <request-id> --wait-approval
zoa breakglass activate <request-id>
kubectl get pods -n cluster-38ae9f84-aa1f-48bd-89e8-2d4611404fa1
# Re-activate before cred expiry while grant still active:
zoa breakglass activate <request-id>

# MC boundary: list only this management cluster's rows
zoa breakglass list -t mc01
zoa breakglass get <request-id> -o json | jq '.req_session_id'

# Laptop when profile requires peer workflow
zoa breakglass approve us-east-1/<request-id>
```

## Special actions

Focused guides for Trusted Actions that need extra context beyond `zoa action describe`.

### Seaplane DB actions

`get_db_resource` and `list_db_gvks` read Seaplane control-plane resources directly from the seaplane-db (Aurora PostgreSQL), bypassing the Kubernetes API. They run on the **RC** ZOA (`ZOA_TARGET_TYPE=rc` on that Lambda) and authenticate to the database with an RDS IAM token. The table holds the Seaplane API custom resources (`hyperfleet.io/v1alpha1`): `Cluster`, `NodePool`, `Placement`, `DNSReservation`, `Index`, `OidcConfig` (all namespaced, one namespace per hosted cluster: `cluster-<uuid>`), and `ManagementCluster` (cluster-scoped).

Resources are keyed by GVK (`Group/Version/Kind`). The core group has an empty group, so if a core resource is ever present its GVK starts with a leading slash (e.g. `/v1/ConfigMap`).

By default the output is a kubectl-style summary table (NAMESPACE, NAME, VERSION, AGE, STATE). Add `-v` for the full objects (spec/status/metadata). To pipe into `jq`, use `-v` and either pipe **stdout** directly (default format) or add **`-o json`** and select the `output` field (execution envelope).

```bash
# Discover which resource types exist (with object counts). Run this first.
zoa action run list_db_gvks --reason ROSAENG-1234

# List all objects of a type across every namespace
zoa action run get_db_resource --reason ROSAENG-1234 --param gvk=hyperfleet.io/v1alpha1/Cluster -A

# List a type within a single hosted-cluster namespace
zoa action run get_db_resource --reason ROSAENG-1234 --param gvk=hyperfleet.io/v1alpha1/NodePool -n cluster-38ae9f84-aa1f-48bd-89e8-2d4611404fa1

# Get a namespaced resource by name (returns the single resource)
zoa action run get_db_resource --reason ROSAENG-1234 --param gvk=hyperfleet.io/v1alpha1/Cluster -n cluster-38ae9f84-aa1f-48bd-89e8-2d4611404fa1 --name jaime1

# Get the cluster-scoped ManagementCluster by name (no namespace)
zoa action run get_db_resource --reason ROSAENG-1234 --param gvk=hyperfleet.io/v1alpha1/ManagementCluster --name mc-01

# Full objects (spec/status/metadata) instead of the summary table
zoa action run get_db_resource --reason ROSAENG-1234 --param gvk=hyperfleet.io/v1alpha1/Cluster -A -v

# Pipe full objects into jq (needs -v for spec/status to exist; -o json wraps output, so index .output[].spec)
zoa action run get_db_resource --reason ROSAENG-1234 --param gvk=hyperfleet.io/v1alpha1/Cluster -A -v -o json | jq '.output[].spec'

# Same, without -o json (needs -v for spec/status to exist; output is the bare array, so index .[].spec)
zoa action run get_db_resource --reason ROSAENG-1234 --param gvk=hyperfleet.io/v1alpha1/Cluster -A -v | jq '.[].spec'
```

**Notes:**

- Run `list_db_gvks` first. A Kind that is not present in the DB returns an empty result rather than an error, so it doubles as a way to confirm the exact GVK string.
- With no `--name`, the action lists; with `--name`, it returns the single matching resource or a not-found error (mirrors `kubectl get <kind> <name>`).
- Omitting `-n`/`-A` lists across all namespaces. `ManagementCluster` is the only cluster-scoped kind (stored with an empty namespace); the rest live in a per-hosted-cluster `cluster-<uuid>` namespace.
- Fully-deleted objects are always excluded; objects still holding finalizers (mid-deletion) are shown as `Terminating`, matching the operator's own view.

## Command flags reference

Per-command flags and filters (global flags are under [Configuration](#global-flags)). Same pillar order as [Commands](#commands): boundary sessions, laptop approval, Trusted Actions, break-glass.

### Boundary sessions (Access Lambda)

#### `session start`

| Flag                       | Short | Description                                                                                                                    |
| -------------------------- | ----- | ------------------------------------------------------------------------------------------------------------------------------ |
| `--reason`                 |       | Reason for this session (required unless `ZOA_REASON` is set on laptop; normally required on laptop; **flag wins over env**)   |
| `--deployment`             | `-d`  | Deployment name (alternative to positional arg)                                                                                |
| `--target`                 | `-t`  | Target ID (alternative to positional arg)                                                                                      |
| `--no-connect`             |       | Provision boundary task and print session metadata; do not open ECS Exec                                                       |
| `--exec-script`            |       | After connect, run a bash script via non-interactive ECS Exec (automation/e2e); incompatible with `--no-connect` and `-o json` |
| `--exec-script-timeout`    |       | Max duration for `--exec-script` (default `10m`)                                                                               |
| `--exec-script-max-output` |       | Max bytes of exec-script PTY output captured on the laptop (default `16777216`, 16 MiB; full transcript in CloudWatch)         |

#### `session join`

| Flag                       | Short | Description                                                                                                            |
| -------------------------- | ----- | ---------------------------------------------------------------------------------------------------------------------- |
| `--exec-script`            |       | Run a bash script inside the boundary via non-interactive ECS Exec; incompatible with `-o json`                        |
| `--exec-script-timeout`    |       | Max duration for `--exec-script` (default `10m`)                                                                       |
| `--exec-script-max-output` |       | Max bytes of exec-script PTY output captured on the laptop (default `16777216`, 16 MiB; full transcript in CloudWatch) |

<a id="session-join"></a>

**Automation parsing (`--exec-script` on `start` or `join`):** do not use **`-o json`** on the same command that runs exec-script — **stdout is the Exec PTY transcript**, not session JSON. Session metadata appears on **stderr**:

- Dispatch: **`✓ <deployment>/<session-uuid> [<target>]`**
- After Exec: hints including **`zoa session join <deployment>/<session-uuid>`**

When wrapping the CLI from Go (or any test harness), capture **combined stdout+stderr** before parsing. **`cli.ParseCompoundSessionIDFromCLIOutput(combined)`** (`internal/cli/session_progress_parse.go`) accepts that merged string and returns the compound id. Unit tests live in `internal/cli/session_progress_parse_test.go`; boundary Exec e2e uses the same pattern when chaining **`join --exec-script`** after **`start --exec-script`** (see [E2E testing — ZOA Access](e2e-testing.md#access-boundary-sessions-zoa-access-e2e)).

**Two-step shell alternative:** **`SESSION_ID=$(zoa session start … --no-connect -o json | jq -r .session_id)`** then **`zoa session join "$SESSION_ID" --exec-script '…'`** — do not run bare **`jq`** on a later line without a pipe or variable (empty stdin). Example one-liner exec-script start remains in the examples section above.

#### `session list`

| Flag       | Short | Description                                                               |
| ---------- | ----- | ------------------------------------------------------------------------- |
| `--status` |       | Filter by status (`creating`, `active`, `terminated`, `failed`)           |
| `--target` | `-t`  | Filter by target cluster                                                  |
| `--since`  |       | Start of time window (default: `24h`). See [Time Formats](#time-formats). |
| `--until`  |       | End of time window (default: now). See [Time Formats](#time-formats).     |
| `--limit`  |       | Max results (max 200, default 50)                                         |

#### `session get`

Compound ID: `<deployment>/<session-uuid>` (same form as `session join` / `session terminate`). Uses the Access API.

#### `session history`

| Flag         | Short | Description                                                               |
| ------------ | ----- | ------------------------------------------------------------------------- |
| `--operator` |       | Filter by operator                                                        |
| `--target`   | `-t`  | Filter by target cluster                                                  |
| `--status`   |       | Filter by status                                                          |
| `--since`    |       | Start of time window (default: `24h`). See [Time Formats](#time-formats). |
| `--until`    |       | End of time window (default: now). See [Time Formats](#time-formats).     |
| `--limit`    |       | Max results (max 200, default 50)                                         |

### Laptop approval (`breakglass approve|reject`, `action approve|reject`)

Positional id only — no command flags beyond globals.

| Where    | Break-glass                         | Trusted Actions                       |
| -------- | ----------------------------------- | ------------------------------------- |
| Laptop   | `approve <deployment>/<request-id>` | `approve <deployment>/<execution-id>` |
| Boundary | `approve <request-id>`              | `approve <execution-id>`              |

Compound **`deployment/`** on the command line sets **`--deployment`** for laptop Access (SSM → Access Function URL) when `ZOA_API_URL` is unset. The CLI sends only the **bare uuid** in the HTTP path (Function URL + `{id}` routing cannot carry `deployment/uuid` as one segment). In boundary, **`ZOA_API_URL`** selects the **API** Lambda — use a bare **`<request-id>`** / **`<execution-id>`** only.

### Trusted Actions (API Lambda)

#### `action catalog` / `action describe`

| Flag            | Description                                                                                     |
| --------------- | ----------------------------------------------------------------------------------------------- |
| `--offline`     | Use the action registry embedded in this CLI build (no API call)                                |
| `--target-type` | Target type: `rc` or `mc` (env: `ZOA_TARGET_TYPE`; required with `--offline` unless env is set) |

**Output formats** for `action catalog`: `table` (default), `json`, `markdown` (offline only — full catalog for Claude Code / docs).

#### `zoa action run` — TA parameters

Trusted Actions declare **parameters** in code (see `zoa action describe <action>`). On `zoa action run`, you pass them in two ways:

#### Shared parameter flags (kubectl-style)

Common **kube-scoped** TA parameters have **dedicated flags** with short forms — same muscle memory as `kubectl`:

| API param        | CLI                                      |
| ---------------- | ---------------------------------------- |
| `namespace`      | `-n` / `--namespace`                     |
| `all_namespaces` | `-A` / `--all-namespaces` (sends `true`) |
| `label_selector` | `-l` / `--selector`                      |
| `verbose`        | `-v` / `--verbose` (sends `true`)        |
| `name`           | `--name`                                 |
| `resource`       | `--resource`                             |
| `gather`         | `--gather` (`must_gather`)               |
| `cluster_id`     | `--cluster-id` (`must_gather` + `hcp`)   |

Use these when the TA accepts the matching parameter — they are equivalent to `--param <api_key>=<value>`.

#### Generic `--param` (repeatable)

Any TA parameter can be set with **`--param key=value`**. Repeat the flag for multiple keys:

```bash
zoa action run get_db_resource --reason ROSAENG-1234 \
  --param gvk=hyperfleet.io/v1alpha1/Cluster -n cluster-38ae9f84-aa1f-48bd-89e8-2d4611404fa1
```

Parameters that have **no** dedicated flag (for example `gvk` on `get_db_resource`, or `extra_namespaces` on `must_gather`) must use `--param`.

**Precedence:** if the same API key is set by both a shared flag and `--param`, the **shared flag wins** (`-n` beats `--param namespace=…`).

**Discovery:** `zoa action describe <action>` lists every parameter, which ones have a shared flag, and the API key name to use in `--param`.

#### `action run`

| Flag                   | Short | Description                                                                                                                                            |
| ---------------------- | ----- | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `--reason`             |       | Reason for this run (required unless `ZOA_REASON` is set; **flag wins over env** — see [Environment variables](#environment-variables-and-precedence)) |
| `--namespace`          | `-n`  | Target namespace                                                                                                                                       |
| `--all-namespaces`     | `-A`  | All namespaces                                                                                                                                         |
| `--name`               |       | Resource name                                                                                                                                          |
| `--resource`           |       | Resource type (for generic actions)                                                                                                                    |
| `--selector`           | `-l`  | Label selector                                                                                                                                         |
| `--verbose`            | `-v`  | Full JSON output (no compact summary)                                                                                                                  |
| `--param`              |       | Any TA parameter as `key=value` (repeatable); see [TA parameters](#zoa-run--ta-parameters)                                                             |
| `--force`              |       | Bypass write cooldown and concurrency limits                                                                                                           |
| `--dry-run`            |       | Execute the dry-run variant of the action                                                                                                              |
| `--execution-mode`     |       | Override execution class: `sync` or `async` (default: TA's declared class)                                                                             |
| `--timeout`            |       | Server-side TA execution timeout (e.g. 60s, 3m; bounded by server max 295s)                                                                            |
| `--no-wait`            |       | Return ID immediately, skip output display                                                                                                             |
| `--wait-approval`      |       | After peer-gated create: poll until approval is decided (does not dispatch)                                                                            |
| `--wait`               |       | Poll until async execution completes (no effect on sync — sync returns inline)                                                                         |
| `--wait-timeout`       |       | Max poll duration when `--wait-approval` or `--wait` is active (default 5m)                                                                            |
| `--wait-poll-interval` |       | Poll frequency when `--wait-approval` or `--wait` is active (default 30s)                                                                              |
| `--gather`             |       | `must_gather` scopes: `hcp`, `mc`, `rc` (comma-separated; must match the ZOA endpoint)                                                                 |
| `--cluster-id`         |       | Hosted cluster UUID (`must_gather` when `--gather` includes `hcp`)                                                                                     |

#### `must_gather`

**Must-gather** is the standard troubleshooting bundle: Kubernetes logs, events, and resource manifests packaged as `output.tar.gz` for offline analysis (compatible with `omc`/`omg`-style layouts).

| `--gather` | Collects                                                                                                                  |
| ---------- | ------------------------------------------------------------------------------------------------------------------------- |
| `hcp`      | One hosted ROSA cluster: hypershift dump + HCP/control-plane namespace diagnostics (MC ZOA only; requires `--cluster-id`) |
| `mc`       | Management cluster platform: platform namespaces (e.g. kube-applier, hypershift), nodes, storage, Karpenter CRs           |
| `rc`       | Regional cluster platform: platform namespaces (e.g. platform-api), Seaplane CRs, nodes, storage, Karpenter CRs           |

Read-only. Produces `output.tar.gz` (`zoa action download`). Mode is async (see MODE column); use `--wait` to block.

```bash
# MC platform
zoa action run must_gather --reason ROSAENG-1234 --gather mc --wait

# RC platform
zoa action run must_gather --reason ROSAENG-1234 --gather rc --wait

# Hosted cluster (MC ZOA only)
zoa action run must_gather --reason ROSAENG-1234 --gather hcp --cluster-id <uuid> --wait

zoa action describe must_gather   # full parameter reference
zoa action download <exec-id> -f /tmp/must-gather.tar.gz
```

Use `zoa action describe must_gather` for parameters such as `extra_namespaces` and `skip_must_gather_image` (pass via `--param` unless a shared flag exists). For kube reads, prefer `-n`, `-A`, `--resource`, `--name`, `-l`, `-v` where applicable.

#### `action list [deployment]` / `action history [deployment]`

**Routing:** With **`ZOA_API_URL`** (boundary), omit **`[deployment]`** — the CLI calls the **API** Lambda. On the laptop (no `ZOA_API_URL`), pass **`[deployment]`** from `zoa deployments`, or global **`--deployment`** / **`ZOA_DEPLOYMENT_NAME`** (precedence: positional arg → flag → env; same Access autodiscovery as `zoa session list <deployment>`).

`list` sends **`mine=true`** (your executions; not audited). `history` is the fleet-wide audit view (same filters plus **`--operator`** on `history` only). Laptop **list/history** hit **Access** (`GET /trusted-actions/runs`); Access does not expose `get` / `output` / `download`. Default table includes **`APPROVAL`**, then **`REVIEWER`** and **`REVIEWED_AT`** (UTC `YYYY-MM-DD HH:MM:SS`) after peer approve/reject. **`OPERATOR`** / **`REVIEWER`** use `ShortOperator` when the stored value is an assumed-role ARN (can happen on temporary **direct API** runs from a laptop without a boundary session; normal paths store a human uid). JSON includes raw fields from the API (decode requires a current `zoa` CLI). Shared flags:

| Flag               | Short | Description                                                                                      |
| ------------------ | ----- | ------------------------------------------------------------------------------------------------ |
| `--status`         |       | Lifecycle: `pending`, `dispatched`, `succeeded`, `failed`, `timed_out`, `rejected`, `expired`, … |
| `--approval`       |       | Workflow: `none`, `pending`, `approved`, `rejected`                                              |
| `--reviewer`       |       | Filter by peer reviewer uid                                                                      |
| `--action`         |       | Filter by action name                                                                            |
| `--operator`       |       | Filter by operator (**`action history` only**)                                                   |
| `--target`         | `-t`  | Filter by target cluster                                                                         |
| `--scope`          |       | Filter by credential scope (`kube`, `aws`)                                                       |
| `--type`           |       | Filter by type (read, write)                                                                     |
| `--execution-mode` |       | Filter by execution class (sync, async)                                                          |
| `--since`          |       | Show entries after this point (default: `24h`). See [Time Formats](#time-formats).               |
| `--until`          |       | Show entries before this point. See [Time Formats](#time-formats).                               |
| `--dry-run`        |       | Show only dry-run executions                                                                     |
| `--limit`          |       | Max results (max 200, default 50)                                                                |

#### `action get` (execution)

| Flag                   | Description                                                                        |
| ---------------------- | ---------------------------------------------------------------------------------- |
| `--include-output`     | Include execution output in display                                                |
| `--include-logs`       | Include execution logs                                                             |
| `--include-all`        | Include both output and logs                                                       |
| `--wait-approval`      | Poll until peer approval is decided (approved/rejected/expired); does not dispatch |
| `--wait`               | Poll until execution reaches terminal status (reconnect; not for approval phase)   |
| `--wait-timeout`       | Max poll duration when `--wait-approval` or `--wait` is active (default 5m)        |
| `--wait-poll-interval` | Poll frequency when `--wait-approval` or `--wait` is active (default 30s)          |

<a id="audit-flags"></a>

#### `audit`

| Flag         | Short | Description                                                                        |
| ------------ | ----- | ---------------------------------------------------------------------------------- |
| `--action`   |       | Filter by action name                                                              |
| `--operator` |       | Filter by operator                                                                 |
| `--target`   | `-t`  | Filter by target cluster                                                           |
| `--method`   |       | Filter by HTTP method (GET, POST)                                                  |
| `--approval` |       | Filter by approval state                                                           |
| `--since`    |       | Show entries after this point (default: `24h`). See [Time Formats](#time-formats). |
| `--until`    |       | Show entries before this point. See [Time Formats](#time-formats).                 |
| `--limit`    |       | Max results (max 200, default 50)                                                  |

**ACTION column:** Trusted Action runs use the **TA name** (`get_db_resource`, …). Session lifecycle uses **`session_*`** (`session_start`, `session_join`, `session_history`, …). Boundary **meta** API reads use reserved names: `runs_list` (`zoa action history`), `run_get` (`zoa action get`), `run_output` / `run_logs` (artifacts), `audit_query` (`zoa audit`). Self-service reads (`zoa action catalog`, `zoa action describe`, `zoa action list`, laptop `zoa targets`, `zoa session list`, `zoa session get`) are **not** audited (no row).

Default table **PATH** omits `/api/v0/` and shows the route family (`trusted-actions/...`, `sessions/...`, `audit`); `-o json` includes the full stored path. See [API reference — audit action values](reference/api-reference.md#audit-action-values).

#### `action output` / `action logs` / `action download`

`output` and `logs` stream artifact bodies to stdout. `download` writes to a file:

#### `action download`

| Flag         | Short | Description                                                 |
| ------------ | ----- | ----------------------------------------------------------- |
| `--file`     | `-f`  | Destination file path (default: `zoa-<id>-<artifact>.json`) |
| `--artifact` |       | Which artifact to download: `output` (default), `logs`      |

### Break-glass (API Lambda)

#### `breakglass catalog` / `describe`

Same catalog flags as `action catalog` / `action describe` for offline mode (`--offline`, `--target-type` / `ZOA_TARGET_TYPE`). Live API uses boundary-injected target type automatically.

| Flag            | Description                                        |
| --------------- | -------------------------------------------------- |
| `--scope`       | Filter: `kube` or `aws`                            |
| `--type`        | Filter: `read`, `write`, or `elevated`             |
| `--offline`     | Embedded profile catalog (no API call)             |
| `--target-type` | Required with `--offline` on laptop unless env set |

#### `breakglass list [deployment]` / `history [deployment]`

Same **deployment** routing as **`action list` / `action history`** (Access on laptop; API in boundary when `ZOA_API_URL` is set). Default table: **`APPROVAL`**, then **`REVIEWER`** and **`REVIEWED_AT`** (same formatting as TA list).

| Flag               | Short | Description                                                        |
| ------------------ | ----- | ------------------------------------------------------------------ |
| `--target`         | `-t`  | Filter `target_cluster` (default: all targets in deployment table) |
| `--profile`        |       | Filter profile name                                                |
| `--since`          |       | `created_at` window start (default `24h`)                          |
| `--until`          |       | `created_at` window end                                            |
| `--status`         |       | Lifecycle: `pending`, `active`, `expired`, `denied`                |
| `--approval`       |       | Workflow: `pending`, `approved`, `rejected`                        |
| `--reviewer`       |       | Peer approver / rejecter (`reviewer` on row)                       |
| `--reviewed-since` |       | `reviewed_at` lower bound                                          |
| `--limit`          |       | Max rows (default 50, max 200)                                     |
| `--operator`       |       | **`history` only** — filter by requester                           |

#### `breakglass request`

| Flag                   | Description                                                                                     |
| ---------------------- | ----------------------------------------------------------------------------------------------- |
| `--reason`             | Ticket (required unless `ZOA_REASON`)                                                           |
| `--wait-approval`      | Poll until peer approval is decided (does **not** call activate). **`--wait`** deprecated alias |
| `--wait-timeout`       | Max poll duration when `--wait-approval` (default `5m`)                                         |
| `--wait-poll-interval` | Poll interval when `--wait-approval` (default `30s`)                                            |

#### `breakglass get`

| Flag                   | Description                                                                                     |
| ---------------------- | ----------------------------------------------------------------------------------------------- |
| `--wait-approval`      | Poll until peer approval is decided (does **not** call activate). **`--wait`** deprecated alias |
| `--wait-timeout`       | Max poll duration when `--wait-approval` (default `5m`)                                         |
| `--wait-poll-interval` | Poll interval when `--wait-approval` (default `30s`)                                            |

Positional **request id** from `request` output, or from `list` / `history`.

#### `breakglass activate`

No command-specific flags (positional request id only). Re-run the same id to refresh credentials before grant TTL expiry.

## Time formats

Both `--since` and `--until` accept the same flexible formats:

| Format              | Example                          | Meaning                                              |
| ------------------- | -------------------------------- | ---------------------------------------------------- |
| Duration            | `1h`, `24h`, `7d`, `30m`, `300s` | Relative to now (subtracted)                         |
| Short date          | `2026-08-25`                     | Start-of-day for `--since`, end-of-day for `--until` |
| RFC3339             | `2026-08-25T14:30:00Z`           | Exact timestamp                                      |
| RFC3339 with offset | `2026-08-25T16:30:00+02:00`      | Exact timestamp (converted to UTC)                   |

**Behavior notes:**

- `--since` defaults to `24h` if not specified (shows last 24 hours)
- `--until` is optional; when omitted, results go up to the present
- Short dates are interpreted inclusively: `--since 2026-08-25` means "from the start of Aug 25" and `--until 2026-08-25` means "through the end of Aug 25"
- Results are always sorted newest-first

**Examples:**

```bash
# Last 24 hours (default)
zoa action history

# Last 7 days
zoa action history --since 7d

# Specific day range (inclusive)
zoa action history --since 2026-08-20 --until 2026-08-25

# Since a specific timestamp
zoa action history --since 2026-08-25T09:00:00Z

# Time window: between 2 hours ago and 30 minutes ago
zoa action history --since 2h --until 30m

# Same filters work on audit
zoa audit --since 7d --target my-cluster
zoa audit --since 2026-08-01 --until 2026-08-15
```

## Shell completion

```bash
source <(zoa completion zsh)     # zsh
source <(zoa completion bash)    # bash
zoa completion fish | source     # fish
```
