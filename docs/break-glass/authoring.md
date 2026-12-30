# Break-glass — Authoring

How to add or change **break-glass profile** definitions in Go (parallel to [Trusted Actions](../trusted-actions/authoring.md)).

## Vocabulary

| Concept            | JSON / UX field | Example                     |
| ------------------ | --------------- | --------------------------- |
| Catalog id         | `name`          | `kube_read`                 |
| Credential surface | `scope`         | `kube`, `aws`               |
| Privilege          | `type`          | `read`, `write`, `elevated` |

CLI: `zoa breakglass catalog`, `zoa breakglass request <profile> --reason <ticket>`. API: `GET /api/v0/breakglass/profiles`, `POST /api/v0/breakglass/{profile}/requests` with JSON `{ "reason" }`.

## Overview

Each profile is a `Definition` in `pkg/breakglass/`: `ProfileMetadata` (including **capabilities** / **restrictions** bullets) plus kube **RBAC** rules or an AWS **role key** for Terraform-mapped IAM.

- Self-registers via `init()` into the global registry (like `pkg/actions`)
- Snapshotted onto DynamoDB at request create (in-flight requests do not change when code deploys)
- Validated by `pkg/breakglass/conformance_test.go` on every PR

**Operator-facing copy** lives in metadata `Capabilities` / `Restrictions` and must match the RBAC/IAM builders in the same PR — those strings are what `zoa breakglass describe` prints. Do not maintain a duplicate summary table in docs; use **describe** or read the profile’s `init()` block.

**Effective RBAC / IAM:** `zoa breakglass describe <profile>` (live API) or offline `zoa breakglass catalog --offline` with `ZOA_TARGET_TYPE` / `--target-type` (same resolver as [Trusted Actions offline catalog](../reference/cli-reference.md#offline-catalog)).

## Shipped profiles (where to look)

| Profile         | Scope | Go source                                              |
| --------------- | ----- | ------------------------------------------------------ |
| `kube_read`     | kube  | `kube_read.go`                                         |
| `kube_write`    | kube  | `kube_write.go`                                        |
| `kube_elevated` | kube  | `kube_elevated.go`                                     |
| `aws_read`      | aws   | `aws_read.go` → `BREAKGLASS_AWS_READ_ROLE_ARN`         |
| `aws_write`     | aws   | `aws_write.go` → `BREAKGLASS_AWS_WRITE_ROLE_ARN`       |
| `aws_elevated`  | aws   | `aws_elevated.go` → `BREAKGLASS_AWS_ELEVATED_ROLE_ARN` |

Kube profiles are **self-contained** (no tier merge). Shared verb helpers: `kube_rbac.go` only.

## Creating a new profile

### 1. Add files

```
pkg/breakglass/my_profile.go
pkg/breakglass/my_profile_test.go   # when logic warrants tests beyond conformance
```

Use underscores in the filename and in the profile **`name`** (`kube_read`, `aws_write`, …).

### 2. Register metadata and RBAC

```go
package breakglass

import (
	"encoding/json"

	"github.com/openshift-online/rosa-seaplane-zoa/pkg/actions"
)

func init() {
	register(&Definition{
		Metadata: ProfileMetadata{
			Name:        "kube_read",
			Scope:       ScopeKube,
			Type:        TypeRead,
			Description: "Read-only kubectl (get/list/watch); no secrets or exec",
			Capabilities: []string{
				"…", // shown in describe CAPABILITIES — keep in sync with RBAC builder
			},
			Restrictions: []string{
				"…",
			},
			Authorization: approval.PeerBGAuth{
				Checks: approval.Checks{
					Directory:  true,
					Title:      true,
					TitleLevel: approval.TitleLevelDefault,
					RootChain:  true,
					Country:    false,
				},
				RequestHours: 24,
				GrantHours:   4,
			}.Catalog(),
			TargetTypes: []string{actions.TargetTypeRC, actions.TargetTypeMC},
		},
		RBAC: kubeReadRBAC,
	})
}

func kubeReadRBAC(targetType string) []actions.RBACRule {
	return []actions.RBACRule{ /* ... */ }
}
```

AWS profiles have no `RBAC` func; the executor maps profile **`name`** to `BREAKGLASS_AWS_*_ROLE_ARN`. IAM policy text lives in **rosa-seaplane** Terraform; **`iam_composition`** in Go is operator-facing only.

### 3. Approval metadata

Peer profiles: **`approval.PeerBGAuth{ Checks, RequestHours, GrantHours }.Catalog()`** — one struct field per line. Trusted actions: **`approval.PeerTAAuth{ Checks, RequestHours, DispatchHours }.Catalog()`**. No peer: **`approval.CatalogAuthorization{ Approval: approval.WireNone }`**. Tier env `ZOA_APPROVAL_ENFORCE_*` gates whether those checks run at approve time; see [approval-workflow.md](../platform/approval-workflow.md#policy-by-tier-interim-s3-directory). Shipped profiles require peer approval.

### 4. Conformance

`go test ./pkg/breakglass/...` is the PR gate (parallel to `pkg/actions/conformance_test.go`):

- Subtest per registered profile id (catalog size from the registry, not hardcoded in docs)
- Metadata, authorization clocks, kube vs aws shape (`RBAC` vs `iam_composition`)
- `ValidateProfile` / `ValidateAllProfiles` — TA forbidden RBAC patterns plus break-glass type rules
- One `*_test.go` and one implementation `.go` per profile id

Extend `shippedApproval` in `conformance_test.go` when the workflow epic adds peer approve to the catalog.

## Catalog dimensions

| Field   | Values                      | Notes                                                    |
| ------- | --------------------------- | -------------------------------------------------------- |
| `scope` | `kube`, `aws`               | Credential surface                                       |
| `type`  | `read`, `write`, `elevated` | Same vocabulary as TA `type` (TA API rejects `elevated`) |
| `name`  | `kube_read`, …              | Profile id for CLI/API request body                      |

## Related code

| Package                               | Role                                                           |
| ------------------------------------- | -------------------------------------------------------------- |
| `pkg/breakglass`                      | Profile catalog (this guide)                                   |
| `internal/cli/breakglassactivegrants` | Boundary `active` JSON; written on activate, read by shell PS1 |
| `pkg/api/breakglass_catalog.go`       | Catalog HTTP; `breakglass_request.go` for requests             |
| `pkg/executor/breakglass_*`           | RBAC + STS on activate                                         |

**Source of truth:** `pkg/breakglass/` and conformance tests — not historical design drafts.
