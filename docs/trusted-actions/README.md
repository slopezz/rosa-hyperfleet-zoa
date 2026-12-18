# Trusted Actions

Default operator path inside a boundary session: **`zoa action catalog`** → **`zoa action describe`** → **`zoa action run`**.

| Document                                                                                            | Audience                                |
| --------------------------------------------------------------------------------------------------- | --------------------------------------- |
| [Operator workflow](../guides/operator-workflow.md)                                                 | SRE end-to-end                          |
| [Architecture](architecture.md)                                                                     | Mental model                            |
| [Execution](execution.md)                                                                           | Sync / async / K8s objects              |
| [Authoring](authoring.md)                                                                           | `pkg/actions/` contributors             |
| [Timeout tuning](timeout-tuning.md)                                                                 | Deadlines and limits                    |
| [CLI reference](../reference/cli-reference.md#trusted-actions-boundary--api-lambda-via-zoa_api_url) | Commands                                |
| [Approval workflow](../platform/approval-workflow.md)                                               | Peer approval (shared with break-glass) |

Break-glass is last resort when no TA fits — [break-glass README](../break-glass/README.md).
