#!/usr/bin/env bash
set -euo pipefail

# Out-of-cgroup atomic upgrade ritual for CompozyOS on Linux (systemd --user).
# Run via systemd-run so restarting the CompozyOS daemon unit does not kill this script:
#
#   systemd-run --user --unit=compozy-safe-upgrade --collect \
#     /path/to/safe-upgrade.sh [--workspace <id>] [--healthcheck-url <url>] [--caller-session <id>] [--allow-auth-pending]

ALLOW_AUTH_PENDING=0
WORKSPACE="${COMPOZY_WORKSPACE:-}"
HEALTHCHECK_URL="${COMPOZY_UPGRADE_HEALTHCHECK_URL:-}"
REPO_PATH="${COMPOZY_UPGRADE_REPO_PATH:-}"
GITHUB_REPO="${COMPOZY_UPGRADE_GITHUB_REPO:-}"
UNIT="${COMPOZY_SERVICE_UNIT:-}"
CALLER_SESSION="${COMPOZY_SESSION_ID:-}"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --allow-auth-pending) ALLOW_AUTH_PENDING=1; shift ;;
    --workspace) WORKSPACE="${2:?missing value for --workspace}"; shift 2 ;;
    --healthcheck-url) HEALTHCHECK_URL="${2:?missing value for --healthcheck-url}"; shift 2 ;;
    --repo-path) REPO_PATH="${2:?missing value for --repo-path}"; shift 2 ;;
    --github-repo) GITHUB_REPO="${2:?missing value for --github-repo}"; shift 2 ;;
    --unit) UNIT="${2:?missing value for --unit}"; shift 2 ;;
    --caller-session) CALLER_SESSION="${2:?missing value for --caller-session}"; shift 2 ;;
    *) echo "Unknown argument: $1" >&2; exit 2 ;;
  esac
done

COMPOZY_HOME="${COMPOZY_HOME:-$HOME/.compozy}"
CACHE_ROOT="${XDG_CACHE_HOME:-$HOME/.cache}"
export PATH="$HOME/.local/bin:$COMPOZY_HOME/bin:/usr/local/bin:/usr/bin:/bin:$PATH"

BIN_PATH="${COMPOZY_BIN:-$(command -v compozy)}"
CFG_PATH="$COMPOZY_HOME/config.toml"
DB_PATH="$COMPOZY_HOME/compozy.db"
REPORT_PATH="$COMPOZY_HOME/logs/last-upgrade-report.txt"

if [[ -z "$UNIT" ]]; then
  for candidate in compozy.service compozy-daemon.service; do
    if systemctl --user cat "$candidate" >/dev/null 2>&1; then
      UNIT="$candidate"
      break
    fi
  done
fi

if [[ -z "$UNIT" ]]; then
  echo "Could not detect a systemd --user unit (pass --unit <name>)." >&2
  exit 2
fi

log() {
  printf '[%s] %s\n' "$(date -Is)" "$*" | tee -a "$REPORT_PATH"
}

mkdir -p "$(dirname "$REPORT_PATH")"
: > "$REPORT_PATH"

log "=== START COMPOZY SAFE UPGRADE RITUAL (unit=$UNIT) ==="

# 1. Pre-flight: confirm host is idle across ALL workspaces and profiles (paginated tasks + busy sessions)
read -r OPEN_TASKS BUSY_SESSIONS < <(python3 - "$CALLER_SESSION" <<'PY'
import json, subprocess, sys

caller_sid = sys.argv[1].strip() if len(sys.argv) > 1 else ""
terminal = {"completed", "cancelled", "canceled"}
busy_states = {"starting", "stopping"}
busy_badges = {"running", "working", "thinking", "starting", "stopping", "waiting-for-permission", "waiting-for-input"}
busy_signals = {"tool_running", "task_lease", "active_child", "active_monitor", "loop_run", "awaiting_reply", "held_permission", "scheduled_wait"}

def run_json(cmd):
    proc = subprocess.run(cmd, capture_output=True, text=True, timeout=25)
    if proc.returncode != 0:
        raise SystemExit(f"cmd failed: {' '.join(cmd[:5])}: {proc.stderr.strip()[:200]}")
    return json.loads(proc.stdout or "{}")

open_tasks = 0
cursor, seen = "", set()
while True:
    cmd = ["compozy", "task", "list", "--all-workspaces", "--all-profiles", "--limit", "100", "-o", "json"]
    if cursor:
        cmd += ["--cursor", cursor]
    data = run_json(cmd)
    for task in data.get("tasks") or []:
        if (task.get("status") or "").lower() not in terminal:
            open_tasks += 1
    page = data.get("page") or {}
    nxt = page.get("next_cursor") or ""
    if not page.get("has_more") or not nxt or nxt in seen:
        break
    seen.add(nxt)
    cursor = nxt

busy_sessions = 0
cursor, seen = "", set()
while True:
    cmd = ["compozy", "session", "list", "--all-workspaces", "--all-profiles", "--all", "--include-health", "--limit", "100", "-o", "json"]
    if cursor:
        cmd += ["--cursor", cursor]
    data = run_json(cmd)
    for sess in data.get("sessions") or []:
        sid = sess.get("id") or ""
        if caller_sid and sid == caller_sid:
            continue
        if not caller_sid and sess.get("agent_name") == "compozy-upgrader":
            continue
        st = (sess.get("state") or "").lower()
        if st == "stopped":
            continue
        badge = (sess.get("badge") or "").lower()
        sigs = {src.get("kind") for src in ((sess.get("supervision") or {}).get("sources") or []) if src.get("state") == "present"}
        if st in busy_states or badge in busy_badges or (sigs & busy_signals):
            busy_sessions += 1
    page = data.get("page") or {}
    nxt = page.get("next_cursor") or ""
    if not page.get("has_more") or not nxt or nxt in seen:
        break
    seen.add(nxt)
    cursor = nxt

print(open_tasks, busy_sessions)
PY
)

OPEN_PRS=0
if [[ -n "$GITHUB_REPO" ]]; then
  OPEN_PRS=$(gh pr list --repo "$GITHUB_REPO" --state open --json number | jq 'length')
fi

EXTRA_WTS=0
if [[ -n "$REPO_PATH" ]]; then
  EXTRA_WTS=$(git -C "$REPO_PATH" worktree list --porcelain | grep -c '^worktree ' | awk '{print ($1 > 1 ? $1 - 1 : 0)}')
fi

log "Pre-flight: open_tasks=$OPEN_TASKS busy_sessions=$BUSY_SESSIONS open_prs=$OPEN_PRS extra_worktrees=$EXTRA_WTS"
if [[ "$OPEN_TASKS" -ne 0 || "$BUSY_SESSIONS" -ne 0 || "$OPEN_PRS" -ne 0 || "$EXTRA_WTS" -ne 0 ]]; then
  log "ABORTED: host is not idle; finish open tasks/sessions/PRs/worktrees before upgrading."
  exit 10
fi

# 2. Check available release
CHECK_JSON=$(compozy update --check -o json)
STATUS=$(echo "$CHECK_JSON" | jq -r '.runtime.status // .status // ""')
FROM_VER=$(echo "$CHECK_JSON" | jq -r '.runtime.current_version // ""')
TO_VER=$(echo "$CHECK_JSON" | jq -r '.runtime.latest_version // ""')

log "Current=$FROM_VER target=$TO_VER status=$STATUS"
if [[ "$STATUS" != "available" || -z "$TO_VER" ]]; then
  log "Already up to date; nothing to apply."
  exit 0
fi

# 3. Temporary rollback snapshot (binary + config.toml + online SQLite backup; never vault/credentials)
SNAP="$CACHE_ROOT/compozy-rollback-${FROM_VER}"
rm -rf "$SNAP"
mkdir -p "$SNAP"
chmod 700 "$SNAP"
cp -a "$BIN_PATH" "$SNAP/compozy"
[[ -f "$CFG_PATH" ]] && cp -a "$CFG_PATH" "$SNAP/config.toml"
python3 - "$DB_PATH" "$SNAP/compozy.db" <<'PY'
import sqlite3, sys
src = sqlite3.connect(sys.argv[1])
dst = sqlite3.connect(sys.argv[2])
src.backup(dst)
dst.close()
src.close()
PY
log "Temporary rollback snapshot created at $SNAP (no vault/credentials)."

rollback() {
  local reason="$1"
  log "!!! AUTOMATIC ROLLBACK TRIGGERED: $reason !!!"
  systemctl --user stop "$UNIT" || true
  sleep 2
  cp -a "$SNAP/compozy" "$BIN_PATH"
  [[ -f "$SNAP/config.toml" ]] && cp -a "$SNAP/config.toml" "$CFG_PATH"
  rm -f "${DB_PATH}-wal" "${DB_PATH}-shm"
  cp -a "$SNAP/compozy.db" "$DB_PATH"
  systemctl --user reset-failed "$UNIT" || true
  systemctl --user start "$UNIT" || true
  sleep 4
  log "Rollback complete. Restored version: $(compozy --version 2>&1 || true)"
  exit 20
}

# 4. Apply update and restart cleanly under systemd
TO_VER_NORM="${TO_VER#v}"
log "Running compozy update (90s timeout)..."
set +e
timeout 90 compozy update -o json >> "$REPORT_PATH" 2>&1
UPD_RC=$?
set -e

INSTALLED_VER=$(compozy --version 2>&1 | awk '{print $2}' | sed 's/^v//' || true)
log "Post compozy update: rc=$UPD_RC installed_ver=$INSTALLED_VER target=$TO_VER_NORM"
if [[ "$INSTALLED_VER" != "$TO_VER_NORM" ]]; then
  rollback "binary version did not advance to $TO_VER_NORM (rc=$UPD_RC, got=$INSTALLED_VER)"
fi

# Guard against PhaseRestarting self-restart loop under systemd --user (#2085)
if [[ -f "$COMPOZY_HOME/update-operation.json" ]] && grep -q '"phase":"restarting"' "$COMPOZY_HOME/update-operation.json"; then
  log "Clearing stale update-operation.json stuck in phase=restarting (binary already at $INSTALLED_VER)."
  rm -f "$COMPOZY_HOME/update-operation.json" "$(dirname "$BIN_PATH")/.compozy.compozy-backup-"*
fi

log "Restarting $UNIT..."
if ! systemctl --user restart "$UNIT"; then
  rollback "$UNIT failed to restart"
fi

READY=0
for _ in $(seq 1 20); do
  if systemctl --user is-active --quiet "$UNIT"; then
    READY=1
    break
  fi
  sleep 2
done
if [[ "$READY" -ne 1 ]]; then
  rollback "$UNIT did not become active within 40s"
fi

# Verify PID stays stable across 8s (catches boot restart loops)
PID1=$(systemctl --user show "$UNIT" -p MainPID --value)
sleep 8
PID2=$(systemctl --user show "$UNIT" -p MainPID --value)
if [[ -z "$PID1" || "$PID1" == "0" || "$PID1" != "$PID2" ]]; then
  rollback "daemon unstable / restart loop detected (PID $PID1 -> $PID2)"
fi

NEW_VER=$(compozy --version 2>&1 || true)
log "Daemon stable (PID=$PID2) on $NEW_VER"

# 5. Post-upgrade smoke tests
AUTH_OUT=$(compozy account status 2>&1 || true)
log "Account status: $(echo "$AUTH_OUT" | tr '\n' ' ' | cut -c1-240)"
AUTH_PENDING=0
if echo "$AUTH_OUT" | grep -qiE 'sign in|signed out|not signed in|login required'; then
  if [[ "$ALLOW_AUTH_PENDING" -eq 1 ]]; then
    AUTH_PENDING=1
    log "NOTICE: upgrade succeeded, interactive sign-in required: compozy account login --no-browser"
  else
    rollback "new release requires interactive sign-in (re-run with --allow-auth-pending after operator approval)"
  fi
fi

if [[ "$AUTH_PENDING" -eq 0 ]]; then
  if ! compozy config validate >> "$REPORT_PATH" 2>&1; then
    rollback "compozy config validate failed after upgrade"
  fi
  if [[ -n "$WORKSPACE" ]]; then
    INST_COUNT=$(compozy agent instance list --workspace "$WORKSPACE" -o json | jq '.instances | length' 2>/dev/null || echo 0)
    log "Active always-on instances in $WORKSPACE: $INST_COUNT"
    if [[ "$INST_COUNT" -lt 1 ]]; then
      rollback "no always-on instances listed in $WORKSPACE after upgrade"
    fi
  fi
fi

if [[ -n "$HEALTHCHECK_URL" ]]; then
  HC_OK=0
  for _ in $(seq 1 5); do
    if curl -fsS "$HEALTHCHECK_URL" >/dev/null 2>&1; then
      HC_OK=1
      break
    fi
    sleep 2
  done
  if [[ "$HC_OK" -ne 1 ]]; then
    rollback "external healthcheck failed: $HEALTHCHECK_URL"
  fi
fi

# 6. Remove temporary rollback snapshot after full validation
rm -rf "$SNAP"
log "=== UPGRADE COMPLETE AND VALIDATED ($FROM_VER -> $NEW_VER) ==="
