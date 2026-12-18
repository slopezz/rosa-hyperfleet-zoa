# Boundary offline catalogs (Trusted Actions + break-glass)

Neither file is committed under this path. On each boundary task start, **`boundary/zoa-boundary-entrypoint.sh`** renders:

```bash
zoa action catalog --offline -o markdown > /home/sre/.claude/ZOA_ACTIONS.md
zoa breakglass catalog --offline -o markdown > /home/sre/.claude/ZOA_BREAKGLASS_PROFILES.md
```

**`ZOA_TARGET_TYPE`** (`rc` or `mc`) is set by **Access** on `RunTask` from target metadata (same as **TYPE** in `zoa targets`). Both commands filter the embedded registry via that env (CLI: `--target-type` or `ZOA_TARGET_TYPE`). The live API remains authoritative when connected.