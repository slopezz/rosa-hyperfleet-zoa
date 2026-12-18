#!/bin/bash
# ZOA Boundary ECS task entrypoint — session bootstrap then keep-alive for ECS Exec.
# Runtime env (ZOA_API_URL, ZOA_TARGET, ZOA_DEPLOYMENT, ZOA_TARGET_TYPE,
# ZOA_SESSION_ID, ZOA_OPERATOR, …) is injected at RunTask (Access Lambda) and/or the task definition (Terraform).

set -euo pipefail

export PATH="/usr/local/bin:/usr/local/aws-cli/v2/current/bin:/usr/bin:/bin${PATH:+:${PATH}}"

_zoa_boundary_banner_path="${ZOA_BOUNDARY_BANNER_PATH:-/etc/zoa-boundary/banner.sh}"
if [[ ! -f "${_zoa_boundary_banner_path}" ]]; then
  echo "FATAL: missing ZOA boundary banner at ${_zoa_boundary_banner_path}" >&2
  exit 1
fi
# shellcheck source=/dev/null
source "${_zoa_boundary_banner_path}"

zoa_sre_home() {
  # ECS task sets HOME=/home/sre; tests override HOME to a writable temp dir.
  echo "${HOME:-/home/sre}"
}

zoa_session_md_path() {
  echo "$(zoa_sre_home)/.claude/ZOA_SESSION.md"
}

zoa_actions_catalog_path() {
  echo "$(zoa_sre_home)/.claude/ZOA_ACTIONS.md"
}

zoa_breakglass_profiles_catalog_path() {
  echo "$(zoa_sre_home)/.claude/ZOA_BREAKGLASS_PROFILES.md"
}

zoa_target_type() {
  if [[ -n "${ZOA_TARGET_TYPE:-}" ]]; then
    echo "${ZOA_TARGET_TYPE}"
    return 0
  fi
  echo "mc"
}

write_zoa_session_md() {
  local target_type
  target_type="$(zoa_target_type)"
  mkdir --parents "$(zoa_sre_home)/.claude"
  {
    echo "# Active ZOA Boundary session"
    echo ""
    echo "| Field | Value |"
    echo "|-------|-------|"
    echo "| Session ID | ${ZOA_SESSION_ID:-unknown} |"
    echo "| Operator | ${ZOA_OPERATOR:-unknown} |"
    echo "| Deployment | ${ZOA_DEPLOYMENT:-unknown} |"
    echo "| Target | ${ZOA_TARGET:-unknown} |"
    echo "| Target type | ${target_type} |"
    echo "| AWS region | ${AWS_REGION:-unknown} |"
    echo "| ZOA API | ${ZOA_API_URL:-unknown} |"
    if [[ -n "${ZOA_REASON:-}" ]]; then
      echo "| Reason | ${ZOA_REASON} |"
    else
      echo "| Reason | *(not set)* |"
    fi
    if [[ -n "${ZOA_SESSION_DEADLINE:-}" ]]; then
      echo "| Session deadline (UTC) | ${ZOA_SESSION_DEADLINE} |"
    fi
    if [[ -n "${ZOA_SESSION_IDLE_TIMEOUT_SECONDS:-}" ]]; then
      echo "| Inactivity termination (no Exec activity) | $(zoa_boundary_format_idle_timeout "${ZOA_SESSION_IDLE_TIMEOUT_SECONDS}") |"
    fi
    echo ""
    echo "**Target type \`${target_type}\`** matches **TYPE** in \`zoa targets\` — \`rc\` = Regional Cluster EKS (one per region); \`mc\` = Management Cluster EKS (HyperShift; may be several per region). kube TAs use this cluster; aws TAs use this cluster's AWS account/region."
    echo ""
    echo "Trusted Actions catalog: \`$(zoa_actions_catalog_path)\` (offline render from embedded CLI registry; live API is authoritative when connected)."
    echo "Break-glass profile catalog: \`$(zoa_breakglass_profiles_catalog_path)\` (offline render from embedded CLI registry; live API is authoritative when connected)."
    echo "Live details: \`zoa action describe <action>\` · Offline: \`zoa action catalog --offline\` · \`zoa breakglass describe <profile>\` · Offline: \`zoa breakglass catalog --offline\` · See CLAUDE.md"
  } > "$(zoa_session_md_path)"
}

install_actions_catalog() {
  local catalog_path
  catalog_path="$(zoa_actions_catalog_path)"
  mkdir --parents "$(zoa_sre_home)/.claude"

  if ! command -v zoa &>/dev/null; then
    echo "FATAL: zoa CLI not found — cannot render offline actions catalog" >&2
    exit 1
  fi

  if ! zoa action catalog --offline -o markdown >"${catalog_path}"; then
    echo "FATAL: zoa action catalog --offline -o markdown failed" >&2
    exit 1
  fi
}

install_breakglass_profiles_catalog() {
  local catalog_path
  catalog_path="$(zoa_breakglass_profiles_catalog_path)"
  mkdir --parents "$(zoa_sre_home)/.claude"

  if ! command -v zoa &>/dev/null; then
    echo "FATAL: zoa CLI not found — cannot render offline break-glass profile catalog" >&2
    exit 1
  fi

  if ! zoa breakglass catalog --offline -o markdown >"${catalog_path}"; then
    echo "FATAL: zoa breakglass catalog --offline -o markdown failed" >&2
    exit 1
  fi
}

require_ecs_exec_logging_bins() {
  local bin
  for bin in script cat; do
    if ! command -v "${bin}" &>/dev/null; then
      echo "FATAL: missing ${bin} — ECS Exec cannot upload session transcripts to CloudWatch" >&2
      exit 1
    fi
  done
}

print_startup_banner() {
  zoa_boundary_print_container_startup_banner
}

main() {
  write_zoa_session_md
  install_actions_catalog
  install_breakglass_profiles_catalog
  require_ecs_exec_logging_bins
  print_startup_banner
  exec "$@"
}

if [[ "${BASH_SOURCE[0]}" == "${0}" ]]; then
  main "$@"
fi
