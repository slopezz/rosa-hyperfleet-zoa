# ZOA Break-glass — Operator guide

Emergency scoped **`kubectl`** / **`aws`** from the **boundary only**, after Trusted Actions. Same session, identity, and API plane as `zoa action run`; different credential path (stock CLIs, not Lambda execution).

| Document                                                             | Audience                                                                         |
| -------------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| [Architecture](architecture.md)                                      | Grant model, planes                                                              |
| [Execution](execution.md)                                            | Activate, shell wiring, three clocks                                             |
| [Evidence](evidence.md)                                              | CloudTrail / EKS audit by `zoa-bg-<request-id>`                                  |
| [Authoring](authoring.md)                                            | `pkg/breakglass/` catalog (like [TA authoring](../trusted-actions/authoring.md)) |
| [E2E testing — break-glass](../e2e-testing.md#break-glass-e2e)       | Boundary exec-script coverage (`bg_*` specs, session flow)                       |
| [Approval workflow](../platform/approval-workflow.md)                | Shared TA + break-glass approval (`none` on shipped profiles today)              |
| [API — break-glass](../reference/api-reference.md#break-glass)       | HTTP routes                                                                      |
| [CLI — break-glass](../reference/cli-reference.md#break-glass)       | Commands                                                                         |
| [HTTP errors](../reference/api-reference.md#break-glass-http-errors) | Operator matrix                                                                  |

## Role

Break-glass grants **time-boxed** kube or aws credentials for work **no TA automates yet**. Policy: each use should produce a follow-up TA (see [operator workflow — break-glass](../guides/operator-workflow.md) and policy below).

**Planes:** `request`, `activate`, and profile catalog reads use the **API Lambda** in the boundary VPC (`ZOA_API_URL`, SigV4 from the **ECS task role**). Human **`operator`** on audit rows uses the same [identity bridge](../platform/identity-bridge.md) as TA dispatch. The laptop never receives break-glass bearer credentials.

**Access Lambda** handles sessions and targets today; **`zoa approve` / `zoa reject`** on the laptop hit shared approve/reject routes (provisional UUID disambiguation — see [approval workflow](../platform/approval-workflow.md#approve--reject-same-uuid-how-does-the-system-know)). Split routes / compound ids are planned for the workflow epic.

## Before break-glass

1. Valid [boundary session](../guides/operator-workflow.md#4-start-session-join-exec-and-ownership) on the **correct target** (RC vs MC — `ZOA_TARGET_TYPE` / `ZOA_SESSION.md`).
2. **Reason** (Jira / PagerDuty) on `request`, same as `zoa action run` (`ZOA_REASON` or `--reason`).
3. Exhaust **`ZOA_ACTIONS.md`** / `zoa action run` for the operation.

Offline hints: `/home/sre/.claude/ZOA_BREAKGLASS_PROFILES.md` (rendered at task start like `ZOA_ACTIONS.md`). Live catalog: `zoa breakglass catalog`, `zoa breakglass describe <profile>`.

## Typical boundary session

All shipped profiles use **`authorization.approval: "none"`** today — the API auto-approves in the same HTTP request as create ([approval workflow](../platform/approval-workflow.md#break-glass)). Peer approval on the laptop is the **normal path when catalog metadata requires it** (workflow epic). **`--wait` on `request` or `get` never calls activate** — only polls until lifecycle **`active`**, **`denied`**, or **`expired`** (`internal/cli/breakglass_flow.go`, `breakglass_get.go`).

**Today** (auto-approve): `request` usually returns **`status=active`** immediately. You can still run **`zoa breakglass get <id> --wait`** after a plain `request`: it exits on the first poll with **`✓ active`** on stderr and stdout fields **`STATUS: active`**, **`APPROVAL: approved`** — same outcome as `request --wait`.

**When peer approval is required** (future catalog): request stays **`pending`** until a peer runs **`zoa approve`** on the laptop; on the boundary, **`zoa breakglass get <id> --wait`** is the usual way to wait for **`active`** before activate (the CLI prints a **`track:`** hint with that command after create).

```bash
# Discovery
zoa breakglass catalog
zoa breakglass describe kube_write

# Create grant (note request-id)
zoa breakglass request kube_write --reason ROSAENG-1234

# Optional: wait for approval decision (works today and with peer approval later)
zoa breakglass get <request-id> --wait
# stderr: ✓ active (Ns)  stdout: STATUS active, APPROVAL approved, GRANT_EXP …

# Arm credentials (same ECS task that created the request)
zoa breakglass activate <request-id>
kubectl get pods -A   # or aws …

# Before credential expiry, while grant still active:
zoa breakglass activate <request-id>
```

| Step             | Where                   | Command                                                          |
| ---------------- | ----------------------- | ---------------------------------------------------------------- |
| Discover         | Boundary                | `zoa breakglass catalog`, `zoa breakglass describe <profile>`    |
| Request          | Boundary                | `zoa breakglass request <profile> --reason TICKET`               |
| Wait for approve | Boundary                | `zoa breakglass get <id> --wait` (or `request … --wait`)         |
| Peer approve     | Laptop                  | `zoa approve <deployment>/<id>` when profile `approval` ≠ `none` |
| Activate         | Boundary (creator task) | `zoa breakglass activate <id>` → stock `kubectl` / `aws`         |
| Refresh creds    | Boundary                | `zoa breakglass activate <same-id>` again before cred TTL        |
| Forensics        | Laptop / AWS            | [Evidence](evidence.md)                                          |

**Activate binding:** only the boundary task that created the request may activate (`creatorTaskId` match). **Target binding:** grant `target_cluster` must match the API Lambda’s `TARGET_CLUSTER` (**403 `target_mismatch`** otherwise). Request and activate on the **same** target VPC (RC grant → RC boundary; MC grant → that MC’s boundary).

### Prompt after activate

The normal ZOA two-line prompt gains a break-glass suffix when `~/.config/zoa/breakglass/active` has grants (`boundary/home-sre/.bashrc.d/11-zoa-breakglass-prompt.bashrc`):

```text
[BG: kube=kube_write grant~3h cred~55m]
```

- **`grant~…`** — time left until **`grant_expires_at`** (grant clock).
- **`cred~…`** — time left until **`credentialExpiresAt`** from the last activate (credential clock). If missing, suffix shows **`cred≤1h`** (platform cap; see `pkg/breakglass/credential.go`).
- Kube and aws grants can both appear, separated by **`|`**.
- `PROMPT_COMMAND` keeps **`KUBECONFIG`** / **`AWS_SHARED_CREDENTIALS_FILE`** in sync; you do not export creds by hand.

Detail: [Two clocks](#two-clocks-grant-vs-credentials).

## List, history, and targets

`zoa breakglass list` and `history` read the **deployment-wide** break-glass DynamoDB table (RC + all MCs in one deployment). Default output includes every target; use **`-t` / `--target`** to filter (e.g. MC session, MC-only view).

That breadth is **not** a credential leak: **activate** and **request** still run only against the API for **your** boundary target. Cross-target rows are visibility for audit; credentials are always scoped to the grant’s target.

Field semantics and filters: [CLI — break-glass](../reference/cli-reference.md#break-glass), [storage](../platform/storage.md).

## Two clocks (grant vs credentials)

Operators see two independent limits:

| Clock           | Meaning                                                                                                   | Operator UX                                                                       |
| --------------- | --------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------- |
| **Grant**       | How long the row stays **`active`** after approve (`grant_expires_at` from profile `default_grant_hours`) | PS1 `grant~…`; `grant_expires` in `get` / `list` / `history`                      |
| **Credentials** | Kube token or STS session lifetime for **this** activate (capped in `pkg/breakglass/credential.go`)       | PS1 `cred~…`; `kubectl` / `aws` fail when creds expire even if grant time remains |

If remaining grant time is below the cloud minimum (kube **10m**, aws **15m** — constants in `credential.go`), activate returns **409 `grant_too_short`**.

Grant expiry is driven by timestamps on the row; the **Worker** later reconciles **`status=expired`** and GCs kube RBAC — it does not advance the grant clock. Detail: [execution — three clocks](execution.md#three-clocks-request-grant-credential), [worker routes](../platform/worker-routes.md).

## Shell wiring (summary)

Break-glass files are **separate** from the ECS task role used by **`zoa`**:

| Tool      | With active grant                                                                           |
| --------- | ------------------------------------------------------------------------------------------- |
| `kubectl` | `KUBECONFIG` → break-glass kubeconfig under `~/.config/zoa/breakglass/`                     |
| `aws`     | `AWS_SHARED_CREDENTIALS_FILE` → `~/.config/zoa/breakglass/aws-credentials` (aws scope only) |
| `zoa`     | Task role only — ignores break-glass files                                                  |

`~/.config/zoa/breakglass/active` tracks at most one active **kube** and one **aws** grant; boundary `PROMPT_COMMAND` applies env vars (see `boundary/home-sre/.bashrc.d/11-zoa-breakglass-prompt.bashrc`). Full diagram: [execution — boundary shell wiring](execution.md#boundary-shell-wiring).

## Related boundary docs

- [Boundary architecture](../boundary/architecture.md) — session lifecycle, Access vs API split
- [Session logging](../boundary/session-logging.md) — Exec transcript vs ZOA audit
- [Operator workflow](../guides/operator-workflow.md) — laptop → boundary path
