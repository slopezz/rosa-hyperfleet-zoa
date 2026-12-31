# ZOA peer approval Rego

Policy package `zoa.approval` evaluates **peer** approve/reject decisions. Go loads the LDAP-shaped directory snapshot from S3 (`directory.json` from **rosa-seaplane-internal**), builds `input`, and runs the embedded bundle via `pkg/approval/rego_eval.go`.

## Tests

```bash
make rego-test
```

`opa test` runs as part of `make test`.

| File | Role |
| ---- | ---- |
| `policy_test.rego` | Title ladder, peer/self basics, country, root chain |
| `policy_matrix_test.rego` | Enforce gates on/off, self vs peer per check, combined strict peer, E2E self bypass vs E2E peer (full checks), stable deny codes |

Go `policy_input_test.go` and `policy_test.go` cover `buildPolicyInput`, E2E Go fast-path before Rego, and embedded Rego integration.

## Input shape

Go supplies `operator`, `reviewer`, `peer.required_title` (resolved from catalog `checks.title` + `checks.title_level` + `ZOA_APPROVAL_TITLE_MIN_LEVEL_DEFAULT` / `ZOA_APPROVAL_TITLE_MIN_LEVEL_STRICT`), optional `peer` country enforcement, directory entries, and `settings.reviewer_reaches_root` from the manager chain walk in Go. Rego settings use `enforce_reviewer_root_chain` (from `ZOA_APPROVAL_ENFORCE_REVIEWER_ROOT_CHAIN`).

Deny results use stable `code` and `reason` fields consumed by the API/CLI.