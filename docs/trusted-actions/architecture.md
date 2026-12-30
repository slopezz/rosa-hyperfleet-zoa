# Trusted Actions — Architecture

**Trusted Actions** are the steady-state operator model: audited, reason-tagged operations invoked with **`zoa action run`** from inside a boundary session. Each action is a registered Go type in `pkg/actions/` with declarative metadata (scope, type, RBAC, parameters, timeouts).

## Planes

| Plane          | Role                                                                                                                     |
| -------------- | ------------------------------------------------------------------------------------------------------------------------ |
| **Boundary**   | Operator runs `zoa action run` with ECS task role → API Lambda                                                           |
| **API Lambda** | Validates, records execution + audit, drives `pkg/executor`                                                              |
| **Worker**     | Poll async Jobs (`status=dispatched`), timeout, peer/dispatch **window expire**, GC — never starts TA runs after approve |
| **EKS / AWS**  | Scoped credentials per execution (`zoa-exec-<id>`)                                                                       |

End-to-end operator path: [Operator workflow](../guides/operator-workflow.md). Shared runtime: [Lambda model](../platform/lambda-model.md).

## Execution classes

| Class       | When                            | Output                                   |
| ----------- | ------------------------------- | ---------------------------------------- |
| **Sync**    | Default for most read/write TAs | Inline HTTP response (+ S3 best-effort)  |
| **Async**   | Long work via `zoa-runner` Job  | `zoa action get` / `zoa action download` |
| **Dry-run** | Linked read TA via `--dry-run`  | Preview without mutate                   |

Technical flows and Kubernetes objects: [execution.md](execution.md).

## Registry and safety

- **Catalog** — compile-time registry; boundary offline markdown from `zoa action catalog --offline`
- **Conformance** — `pkg/actions/conformance_test.go` gates metadata, RBAC, timeouts
- **Cooldown / concurrency** — per target; `--force` bypass (audited)
- **HCP protection** — `get_secret` blocks `cluster-*` namespaces and kubeconfig secret names. `get_hosted_kubeconfig` reads one admin kubeconfig on an MC.

Authoring new actions: [authoring.md](authoring.md).

## Approval

TA and break-glass share peer-approval when catalog metadata requires it (`reboot_rds_instance` + break-glass profiles are peer; most other TAs use **`approval: none`**). Approve does **not** run the TA; the operator dispatches with **`zoa action run <uuid>`** on the API. Design: [approval workflow](../platform/approval-workflow.md).

## Related

- [Authoring](authoring.md)
- [Execution](execution.md)
- [CLI — Trusted Actions](../reference/cli-reference.md#trusted-actions-boundary--api-lambda-via-zoa_api_url)
- [API — TA dispatch](../reference/api-reference.md)
