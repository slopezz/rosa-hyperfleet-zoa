# Break-glass — Architecture

**Break-glass** grants **time-boxed**, profile-scoped credentials so an operator can run stock **`kubectl`** / **`aws`** when no [Trusted Action](../trusted-actions/README.md) covers the work. Same **API Lambda** and [identity bridge](../platform/identity-bridge.md) as `zoa action run`; different outcome — interactive CLIs with local kubeconfig / AWS cred files.

## Planes

| Plane             | Role                                                        |
| ----------------- | ----------------------------------------------------------- |
| **Boundary**      | `request`, `get --wait-approval`, `activate` over task role |
| **API Lambda**    | Persist grant, issue tokens / STS, audit                    |
| **Worker**        | Grant expiry, kube RBAC GC                                  |
| **Laptop (peer)** | `zoa breakglass approve                                     | reject <deployment>/<request-id>` on **Access** |

The laptop never receives break-glass bearer credentials.

## Grant model

| Field / concept          | Meaning                                                                 |
| ------------------------ | ----------------------------------------------------------------------- |
| **Profile**              | Catalog entry (`kube_read`, `aws_write`, …) — [authoring](authoring.md) |
| **`status`**             | Lifecycle: `pending`, `active`, `expired`, `denied`                     |
| **`approval`**           | Workflow: `pending`, `approved`, `rejected` (distinct from `status`)    |
| **`request_expires_at`** | Pending window                                                          |
| **`grant_expires_at`**   | Active grant window after approve                                       |

Shipped profiles require **peer approval** at create (`approval=pending`, `status=pending`). Approve does not activate — only **`zoa breakglass activate`** on the boundary does. [approval workflow](../platform/approval-workflow.md).

## Policy

Every break-glass use should drive a follow-up TA. Operator hub: [README.md](README.md).

## Related

- [Execution](execution.md) — activate, shell wiring, three clocks
- [Evidence](evidence.md) — EKS audit / CloudTrail by `zoa-bg-<id>`
- [Storage — break-glass](../platform/storage.md#break-glass)
