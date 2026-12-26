"""Fail-closed daemon idleness inspection via `compozy status -o json`."""

import json

from process_io import CancelledError, invoke_runner, resolve_compozy_bin

STATUS_TIMEOUT = 8.0

IDLE_SESSION_BADGES = frozenset({"idle", "done", "stopped", "failed"})
BUSY_SESSION_STATUSES = frozenset({"starting", "stopping"})
TERMINAL_TASK_RUN_STATUSES = frozenset({
    "completed",
    "failed",
    "canceled",
    "cancelled",
    "timed_out",
})


def strict_nonneg_int(value, allow_missing: bool = False):
    """Parse a non-negative integer strictly; return None if invalid."""
    if value is None:
        return 0 if allow_missing else None
    if isinstance(value, bool):
        return None
    if isinstance(value, int):
        return value if value >= 0 else None
    return None


def closed_idle() -> dict:
    return {
        "idle": False,
        "daemon_status": "unknown",
        "busy_sessions": -1,
        "queued_tasks": -1,
        "active_task_runs": -1,
    }


def _sum_badge_counts(by_badge):
    if by_badge is None:
        return 0
    if not isinstance(by_badge, dict):
        return None
    total = 0
    for badge, count in by_badge.items():
        parsed = strict_nonneg_int(count)
        if parsed is None:
            return None
        if str(badge).strip().lower() not in IDLE_SESSION_BADGES:
            total += parsed
    return total


def _sum_status_counts(by_status):
    if by_status is None:
        return 0
    if not isinstance(by_status, dict):
        return None
    total = 0
    for state, count in by_status.items():
        parsed = strict_nonneg_int(count)
        if parsed is None:
            return None
        if str(state).strip().lower() in BUSY_SESSION_STATUSES:
            total += parsed
    return total


def _sum_active_tasks(tasks: dict):
    queued = strict_nonneg_int(tasks.get("queue_depth_total"), allow_missing=True)
    if queued is None:
        return None, None
    active = 0
    run_totals = tasks.get("run_totals")
    if isinstance(run_totals, list):
        for entry in run_totals:
            if not isinstance(entry, dict):
                return None, None
            parsed = strict_nonneg_int(entry.get("count"))
            if parsed is None:
                return None, None
            raw_status = entry.get("status")
            if not isinstance(raw_status, str) or not raw_status.strip():
                return None, None
            run_status = raw_status.strip().lower()
            if run_status not in TERMINAL_TASK_RUN_STATUSES:
                active += parsed
    elif isinstance(run_totals, dict):
        for run_status, count in run_totals.items():
            parsed = strict_nonneg_int(count)
            if parsed is None:
                return None, None
            if not isinstance(run_status, str) or not run_status.strip():
                return None, None
            norm = run_status.strip().lower()
            if norm not in TERMINAL_TASK_RUN_STATUSES:
                active += parsed
    elif run_totals is not None:
        return None, None
    orphans = strict_nonneg_int(tasks.get("active_orphan_runs"), allow_missing=True)
    if orphans is None:
        return None, None
    active += orphans
    stuck = tasks.get("stuck_runs")
    if isinstance(stuck, list):
        active += len(stuck)
    elif stuck is not None:
        stuck_count = strict_nonneg_int(stuck)
        if stuck_count is None:
            return None, None
        active += stuck_count
    return queued, active


def _execution_counts(payload):
    """Prefer current counters. Only older daemons omit loop_executions."""
    if "loop_executions" not in payload:
        tasks = payload.get("tasks")
        return _sum_active_tasks(tasks) if isinstance(tasks, dict) else (None, None)
    loops = payload["loop_executions"]
    if not isinstance(loops, dict):
        return None, None
    queued = strict_nonneg_int(loops.get("queue_depth_total"))
    active = strict_nonneg_int(loops.get("active_executions"))
    orphans = strict_nonneg_int(loops.get("active_orphan_executions"))
    stuck = loops.get("stuck_executions", [])
    if None in (queued, active, orphans) or not isinstance(stuck, list):
        return None, None
    # Both diagnostics can describe the same active execution.
    if orphans > active or len(stuck) > active:
        return None, None
    return queued, active


def check_daemon_idle(
    runner=None,
    compozy_bin=None,
    cancel_event=None,
    register_proc=None,
    timeout: float = STATUS_TIMEOUT,
) -> dict:
    """Report daemon idleness strictly using the public StatusPayload contract.

    Fails closed (idle False with -1 counters) on any error, malformed counter,
    or unknown non-idle badge so a busy daemon is never mistaken for idle.
    """
    if timeout <= 0:
        return closed_idle()
    binary = compozy_bin or resolve_compozy_bin()
    cmd = [binary, "status", "-o", "json"]
    try:
        result = invoke_runner(
            runner,
            cmd,
            timeout=timeout,
            cancel_event=cancel_event,
            register_proc=register_proc,
        )
    except CancelledError:
        raise
    except Exception:
        return closed_idle()
    try:
        if getattr(result, "returncode", 1) != 0:
            return closed_idle()
        payload = json.loads(getattr(result, "stdout", "") or "")
        if not isinstance(payload, dict):
            return closed_idle()
        raw_daemon = payload.get("daemon")
        raw_sessions = payload.get("sessions")
        daemon = {} if raw_daemon is None else raw_daemon
        sessions = {} if raw_sessions is None else raw_sessions
        if not (isinstance(daemon, dict) and isinstance(sessions, dict)):
            return closed_idle()
        daemon_status = str(daemon.get("status", "unknown") or "unknown")
        busy_by_badge = _sum_badge_counts(sessions.get("by_badge"))
        busy_by_status = _sum_status_counts(sessions.get("by_status"))
        queued, active = _execution_counts(payload)
        if None in (busy_by_badge, busy_by_status, queued, active):
            return closed_idle()
        busy = max(busy_by_badge, busy_by_status)
        idle = daemon_status == "running" and busy == 0 and queued == 0 and active == 0
        return {
            "idle": idle,
            "daemon_status": daemon_status,
            "busy_sessions": busy,
            "queued_tasks": queued,
            "active_task_runs": active,
        }
    except Exception:
        return closed_idle()
