# Shared runtime (`docs/platform/`)

Cross-pillar implementation: one **`zoa-lambda`** image (`HANDLER_MODE` = `api` | `worker` | `access`), DynamoDB, S3, Worker schedules, identity, approval, observability.

**Not** the same as pillar `architecture.md` files (`boundary/`, `trusted-actions/`, `break-glass/`) — those describe pillar design; **`platform/`** is shared code paths.

| Document                                                    | Contents                                    |
| ----------------------------------------------------------- | ------------------------------------------- |
| [Lambda model](lambda-model.md)                             | Three modes, event routing                  |
| [Implementation](implementation.md)                         | `pkg/*` map, streaming, env vars, safety    |
| [Storage](storage.md)                                       | DynamoDB + S3                               |
| [Worker routes](worker-routes.md)                           | Reconciler, GC, reaper, execute             |
| [Identity bridge](identity-bridge.md)                       | Task id → operator (TA, break-glass, audit) |
| [Approval workflow](approval-workflow.md)                   | TA + break-glass peer approval (today)      |
| [Approval workflow proposal](approval-workflow-proposal.md) | Epic: directory, routing, shared package    |
| [Observability](observability.md)                           | EMF, Grafana                                |

Pillar execution detail:

- [Boundary execution](../boundary/execution.md)
- [Trusted Actions execution](../trusted-actions/execution.md)
- [Break-glass execution](../break-glass/execution.md)
