# ZOA Documentation

**Zero Operator Access (ZOA)** is the audited operator access model for ROSA Seaplane. No standing cluster admin, no laptop-side `kubectl` — every action flows through an audited, reason-tagged path.

Platform Terraform and accounts: [ZOA architecture (rosa-seaplane)](https://github.com/openshift-online/rosa-seaplane/blob/main/docs/design/zoa-architecture.md). Behavior and CLI/API contracts: **this repo** (this page is the only doc index).

## Start here

| You are…        | Read                                                                                                     |
| --------------- | -------------------------------------------------------------------------------------------------------- |
| **Operator**    | [Operator workflow](guides/operator-workflow.md) — laptop → boundary → TA / break-glass → terminate      |
| **TA author**   | [Trusted Actions](trusted-actions/authoring.md) — writing, testing, conformance gates                    |
| **Break-glass** | [Break-glass — operator guide](break-glass/README.md) — last resort: request → `get --wait` → `activate` |
| **Contributor** | [Shared runtime](platform/README.md) · [Development](development.md) · [E2E testing](e2e-testing.md)     |

## Guides

Operator procedures and laptop-side behavior.

| Document                                                | Description                                                |
| ------------------------------------------------------- | ---------------------------------------------------------- |
| [Operator workflow](guides/operator-workflow.md)        | Login → session → API plane (TA + break-glass) → terminate |
| [Deployment discovery](guides/deployments-discovery.md) | Failover, `--deployments-region`, DR `--access-url`        |

## Boundary (sessions pillar)

| Document                                       | Description                    |
| ---------------------------------------------- | ------------------------------ |
| [Boundary — README](boundary/README.md)        | Hub                            |
| [Architecture](boundary/architecture.md)       | Control plane, SSM, lifecycle  |
| [Execution](boundary/execution.md)             | Access Lambda session plane    |
| [Container image](boundary/container-image.md) | `zoa-boundary`                 |
| [Session logging](boundary/session-logging.md) | CloudWatch Exec forensics      |
| [Session reaper](boundary/session-reaper.md)   | Deadline, idle, stale creating |

## Trusted Actions (pillar)

| Document                                              | Description               |
| ----------------------------------------------------- | ------------------------- |
| [Trusted Actions — README](trusted-actions/README.md) | Hub                       |
| [Architecture](trusted-actions/architecture.md)       | Registry, scopes, safety  |
| [Execution](trusted-actions/execution.md)             | Sync / async, K8s objects |
| [Authoring](trusted-actions/authoring.md)             | `pkg/actions/`            |
| [Timeout tuning](trusted-actions/timeout-tuning.md)   | TA deadlines and limits   |

## Break-glass (pillar)

| Document                                      | Description                             |
| --------------------------------------------- | --------------------------------------- |
| [Break-glass — README](break-glass/README.md) | Operator flow, two clocks               |
| [Architecture](break-glass/architecture.md)   | Grant model, planes                     |
| [Execution](break-glass/execution.md)         | Activate, shell wiring, GC              |
| [Authoring](break-glass/authoring.md)         | `pkg/breakglass/`                       |
| [Evidence](break-glass/evidence.md)           | CloudTrail / EKS audit by `zoa-bg-<id>` |

**Policy:** break-glass is a one-time escape hatch; each use should produce a follow-up TA.

## Shared runtime (`docs/platform/`)

Cross-pillar Lambda, storage, identity, approval, observability. **Not** the same as `boundary/architecture.md` or pillar `architecture.md` files.

| Document                                                             | Description                              |
| -------------------------------------------------------------------- | ---------------------------------------- |
| [README](platform/README.md)                                         | Map of shared docs                       |
| [Lambda model](platform/lambda-model.md)                             | API, Worker, Access                      |
| [Implementation](platform/implementation.md)                         | `pkg/*` code map                         |
| [Storage](platform/storage.md)                                       | DynamoDB, S3                             |
| [Worker routes](platform/worker-routes.md)                           | Scheduled phases (TA + BG + sessions)    |
| [Identity bridge](platform/identity-bridge.md)                       | Task id → operator                       |
| [Approval workflow](platform/approval-workflow.md)                   | TA + break-glass peer approval           |
| [Approval workflow proposal](platform/approval-workflow-proposal.md) | Epic design (directory, CLI, TA execute) |
| [Observability](platform/observability.md)                           | EMF, Grafana                             |

## Reference

| Document                                    | Description               |
| ------------------------------------------- | ------------------------- |
| [CLI reference](reference/cli-reference.md) | Commands, flags, examples |
| [API reference](reference/api-reference.md) | HTTP routes               |

## Engineering

| Document                      | Description                    |
| ----------------------------- | ------------------------------ |
| [Development](development.md) | Build, test, lint, images      |
| [E2E testing](e2e-testing.md) | Functional + monitoring suites |
| [Konflux](konflux.md)         | Component pipelines            |

## Doc conventions

- **`docs/README.md`** — single index for all ZOA docs.
- **`guides/`** — cross-pillar operator procedures.
- **`boundary/`**, **`trusted-actions/`**, **`break-glass/`** — three pillars; homologous files where applicable: `README.md`, `architecture.md`, `execution.md`, `authoring.md` (TA + BG only).
- **`platform/`** — shared runtime (Lambda image, storage, identity bridge, approval, observability).
- **`reference/`** — CLI and API contracts; keep in sync with code.

Platform ADRs live in **rosa-seaplane**; implementation detail lives here with the code.
