"""Zero-token CompozyOS release monitor.

Polls `compozy update --check` and emits at most one heartbeat item per new
release. When the install is up to date the poll returns no items, so the
agent layer spends zero tokens on triage.
"""

import hashlib
import json
import time

from daemon_status import (
    BUSY_SESSION_STATUSES,
    IDLE_SESSION_BADGES,
    STATUS_TIMEOUT,
    TERMINAL_TASK_RUN_STATUSES,
    check_daemon_idle,
    closed_idle,
)
from process_io import (
    CancelledError,
    EXTENSION_VERSION,
    GITHUB_TIMEOUT,
    MAX_GITHUB_RESPONSE_BYTES,
    MAX_SUBPROCESS_OUTPUT_BYTES,
    MAX_URL_BYTES,
    RateLimitedError,
    SafeGitHubRedirectHandler,
    bound_utf8,
    default_runner,
    empty_metadata,
    fetch_release_metadata,
    invoke_runner,
    is_valid_https_url,
    normalize_version,
    resolve_compozy_bin,
    sanitize_item_key,
    terminate_proc,
)

POLL_BUDGET_SECONDS = 25.0
UPDATE_TIMEOUT = 15.0
MIN_STATUS_BUDGET = 1.0
MIN_METADATA_BUDGET = 2.0
MAX_SUMMARY_BYTES = 1000
MAX_ATTRIBUTES_BYTES = 1800
MAX_VERSION_SEGMENT_LEN = 70
DEFAULT_MAX_STATE_BYTES = 16 * 1024

IDLE_UPDATE_STATUSES = frozenset({"up-to-date", "updated"})


def _get_field(runtime: dict, payload: dict, key: str, default=None):
    if isinstance(runtime, dict) and key in runtime and runtime.get(key) not in (None, ""):
        return runtime.get(key)
    if isinstance(payload, dict) and key in payload and payload.get(key) not in (None, ""):
        return payload.get(key)
    return default


def _as_bool(value, default: bool = False) -> bool:
    if value is None:
        return default
    if isinstance(value, bool):
        return value
    if isinstance(value, str):
        lowered = value.strip().lower()
        if lowered in ("1", "true", "yes", "on"):
            return True
        if lowered in ("0", "false", "no", "off"):
            return False
        return default
    if isinstance(value, (int, float)):
        return value != 0
    return default


def _is_rate_limit_message(text: str) -> bool:
    lowered = (text or "").lower()
    return (
        "rate limit" in lowered
        or "rate_limit" in lowered
        or "ratelimit" in lowered
        or "http 429" in lowered
        or "status 429" in lowered
    )


def check_update(
    runner=None,
    compozy_bin=None,
    cancel_event=None,
    register_proc=None,
    timeout: float = UPDATE_TIMEOUT,
) -> dict:
    """Run `compozy update --check -o json` and parse the runtime payload."""
    binary = compozy_bin or resolve_compozy_bin()
    cmd = [binary, "update", "--check", "-o", "json"]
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
    except Exception as exc:
        raise RuntimeError(
            bound_utf8("compozy update --check failed: %s" % exc, 500)
        )
    if getattr(result, "returncode", 1) != 0:
        detail = getattr(result, "stderr", "") or getattr(result, "stdout", "")
        msg = bound_utf8(
            "compozy update --check exited %s: %s"
            % (getattr(result, "returncode", "?"), detail),
            500,
        )
        if _is_rate_limit_message(detail):
            raise RateLimitedError(msg)
        raise RuntimeError(msg)
    try:
        payload = json.loads(getattr(result, "stdout", "") or "")
    except (ValueError, TypeError) as exc:
        raise RuntimeError(
            bound_utf8("compozy update --check returned invalid JSON: %s" % exc, 500)
        )
    if not isinstance(payload, dict):
        raise RuntimeError("compozy update --check returned invalid JSON payload")
    runtime = payload.get("runtime") or {}
    if not isinstance(runtime, dict):
        runtime = {}
    status = str(_get_field(runtime, payload, "status", "") or "")
    managed = _as_bool(_get_field(runtime, payload, "managed", None), default=False)
    raw_available = _get_field(runtime, payload, "available", None)
    available = _as_bool(raw_available, default=(status == "available"))
    raw_supported = _get_field(runtime, payload, "supported", None)
    supported_default = (status == "available") and (not managed)
    supported = _as_bool(raw_supported, default=supported_default)
    return {
        "status": status,
        "available": available,
        "supported": supported,
        "current_version": str(_get_field(runtime, payload, "current_version", "") or ""),
        "latest_version": str(_get_field(runtime, payload, "latest_version", "") or ""),
        "install_method": str(_get_field(runtime, payload, "install_method", "") or ""),
        "managed": managed,
        "release_url": str(_get_field(runtime, payload, "release_url", "") or ""),
        "recommendation": str(_get_field(runtime, payload, "recommendation", "") or ""),
        "last_error": str(_get_field(runtime, payload, "last_error", "") or ""),
    }


def _positive_limit(limits: dict, key: str, default: int) -> int:
    raw = (limits or {}).get(key)
    if isinstance(raw, bool) or raw is None:
        return default
    try:
        val = int(raw)
    except (TypeError, ValueError):
        return default
    return val if val > 0 else default


def _attributes_size(attributes: dict) -> int:
    return len(json.dumps(attributes, separators=(",", ":")).encode("utf-8"))


def _trim_attributes(attributes: dict) -> dict:
    """Keep serialized attributes strictly within MAX_ATTRIBUTES_BYTES."""
    result = dict(attributes)
    caps = (
        ("release_title", 200),
        ("recommendation", 300),
        ("install_method", 128),
        ("published_at", 64),
        ("current_version", 128),
        ("latest_version", 128),
    )
    for field, cap in caps:
        value = str(result.get(field) or "")
        if len(value.encode("utf-8")) > cap:
            result[field] = bound_utf8(value, cap)
    shrinkable = (
        "release_title",
        "recommendation",
        "published_at",
        "install_method",
        "latest_version",
        "current_version",
    )
    while _attributes_size(result) > MAX_ATTRIBUTES_BYTES:
        candidates = [k for k in shrinkable if result.get(k)]
        if not candidates:
            break
        longest = max(candidates, key=lambda k: len(str(result[k]).encode("utf-8")))
        encoded = str(result[longest]).encode("utf-8")
        target = max(0, len(encoded) - max(32, len(encoded) // 2))
        result[longest] = bound_utf8(str(result[longest]), target)
    return result


def _fit_state(state: dict, max_bytes: int):
    if max_bytes <= 0:
        return None
    size = len(json.dumps(state, separators=(",", ":")).encode("utf-8"))
    return state if size <= max_bytes else None


def _build_item_key(current: str, latest: str) -> str:
    norm_cur = normalize_version(current)
    norm_lat = normalize_version(latest)
    raw = "compozy-release:%s..%s" % (norm_cur, norm_lat)
    if (
        len(norm_cur.encode("utf-8")) <= MAX_VERSION_SEGMENT_LEN
        and len(norm_lat.encode("utf-8")) <= MAX_VERSION_SEGMENT_LEN
        and ".." not in norm_cur
        and ".." not in norm_lat
        and len(raw) <= 200
        and sanitize_item_key(raw) == raw
    ):
        return raw
    digest = hashlib.sha256((norm_cur + "\x00" + norm_lat).encode("utf-8")).hexdigest()[:12]
    cur_seg = bound_utf8(norm_cur, MAX_VERSION_SEGMENT_LEN)
    lat_seg = bound_utf8(norm_lat, MAX_VERSION_SEGMENT_LEN)
    return sanitize_item_key("compozy-release:%s..%s:%s" % (cur_seg, lat_seg, digest))


def poll_releases(
    request: dict,
    runner=None,
    http_get=None,
    compozy_bin=None,
    cancel_event=None,
    register_proc=None,
    poll_budget: float = POLL_BUDGET_SECONDS,
) -> dict:
    """Build at most one heartbeat item for a newer CompozyOS release."""
    if not isinstance(request, dict):
        raise ValueError("request must be an object")
    raw_params = request.get("params")
    params = {} if raw_params is None else raw_params
    if not isinstance(params, dict):
        raise ValueError("params must be an object")
    raw_state = request.get("state")
    state = raw_state if isinstance(raw_state, dict) else {}
    dry_run = bool(request.get("dry_run"))
    raw_limits = request.get("limits")
    limits = raw_limits if isinstance(raw_limits, dict) else {}

    max_state_bytes = _positive_limit(limits, "max_state_bytes", DEFAULT_MAX_STATE_BYTES)
    summary_budget = min(
        _positive_limit(limits, "max_summary_bytes", MAX_SUMMARY_BYTES),
        MAX_SUMMARY_BYTES,
    )
    raw_max_items = limits.get("max_items")
    max_items = None
    if raw_max_items is not None and not isinstance(raw_max_items, bool):
        try:
            max_items = int(raw_max_items)
        except (TypeError, ValueError):
            max_items = None

    deadline = time.monotonic() + max(1.0, float(poll_budget))
    update_budget = min(UPDATE_TIMEOUT, max(0.5, deadline - time.monotonic()))
    update = check_update(
        runner=runner,
        compozy_bin=compozy_bin,
        cancel_event=cancel_event,
        register_proc=register_proc,
        timeout=update_budget,
    )
    status = update.get("status", "")
    available = bool(update.get("available"))
    supported = bool(update.get("supported"))
    current = str(update.get("current_version") or "")
    latest = str(update.get("latest_version") or "")
    managed = bool(update.get("managed"))
    install_method = str(update.get("install_method") or "")
    release_url = str(update.get("release_url") or "")
    recommendation = str(update.get("recommendation") or "")
    last_error = str(update.get("last_error") or "")

    if status == "failed":
        raw_detail = last_error or "compozy update --check reported status=failed"
        detail = bound_utf8(raw_detail, 500)
        if _is_rate_limit_message(raw_detail):
            raise RateLimitedError(detail)
        raise RuntimeError(detail)

    norm_cur = normalize_version(current)
    norm_lat = normalize_version(latest)
    is_up_to_date = (
        status in IDLE_UPDATE_STATUSES
        or (status == "available" and norm_lat and norm_cur == norm_lat)
        or (status == "unsupported" and not available and norm_cur and norm_cur == norm_lat)
    )
    if is_up_to_date:
        if dry_run:
            return {"items": []}
        reset_state = _fit_state(
            {"last_seen_version": bound_utf8(norm_cur, 128)}, max_state_bytes
        )
        return {"items": [], "state": reset_state} if reset_state is not None else {"items": []}

    has_newer = (
        (status == "available" or (status == "unsupported" and available))
        and bool(norm_lat)
        and norm_cur != norm_lat
    )
    if not has_newer:
        return {"items": []}

    key = _build_item_key(current, latest)
    if not dry_run and not params.get("force") and state.get("notified_key") == key:
        return {"items": []}
    if max_items is not None and max_items <= 0:
        return {"items": []}

    rem_status = deadline - time.monotonic()
    if rem_status < MIN_STATUS_BUDGET:
        idle_info = closed_idle()
    else:
        idle_info = check_daemon_idle(
            runner=runner,
            compozy_bin=compozy_bin,
            cancel_event=cancel_event,
            register_proc=register_proc,
            timeout=min(STATUS_TIMEOUT, rem_status),
        )
    if cancel_event is not None and cancel_event.is_set():
        raise CancelledError("poll cancelled")

    rem_meta = deadline - time.monotonic()
    if params.get("fetch_github_release", True) and rem_meta >= MIN_METADATA_BUDGET:
        metadata = fetch_release_metadata(
            latest,
            http_get=http_get,
            timeout=min(GITHUB_TIMEOUT, rem_meta),
            cancel_event=cancel_event,
        )
    else:
        metadata = empty_metadata()
    published_at = str(metadata.get("published_at") or "")
    release_title = str(metadata.get("title") or "")
    self_update_supported = (status == "available") and (not managed) and supported

    parts = ["CompozyOS %s is available (current %s)" % (latest, current)]
    if install_method:
        parts.append("Install method: %s" % install_method)
    parts.append("Managed install: %s" % ("yes" if managed else "no"))
    parts.append("Self-update supported: %s" % ("yes" if self_update_supported else "no"))
    parts.append(
        "Daemon idle: %s (busy sessions %d, queued tasks %d, active runs %d)"
        % (
            "yes" if idle_info.get("idle") else "no",
            idle_info.get("busy_sessions", -1),
            idle_info.get("queued_tasks", -1),
            idle_info.get("active_task_runs", -1),
        )
    )
    if published_at:
        parts.append("Published: %s" % published_at)
    if release_title:
        parts.append("Release: %s" % release_title)
    if (managed or not self_update_supported) and recommendation:
        parts.append("Recommendation: %s" % recommendation)
    if release_url:
        parts.append("Release notes: %s" % release_url)
    summary = bound_utf8(". ".join(parts) + ".", summary_budget)

    url = release_url.strip() if is_valid_https_url(release_url) else ""
    attributes = _trim_attributes({
        "kind": "compozy_release",
        "current_version": current,
        "latest_version": latest,
        "install_method": install_method,
        "managed": managed,
        "self_update_supported": self_update_supported,
        "recommendation": recommendation,
        "published_at": published_at,
        "daemon_idle": bool(idle_info.get("idle")),
        "busy_sessions": idle_info.get("busy_sessions", -1),
        "queued_tasks": idle_info.get("queued_tasks", -1),
        "active_task_runs": idle_info.get("active_task_runs", -1),
        "release_title": release_title,
    })

    item = {
        "key": key,
        "title": bound_utf8(
            "CompozyOS %s available (current %s)" % (latest, current), 200
        ),
        "summary": summary,
        "attributes": attributes,
    }
    if url:
        item["url"] = url
    if dry_run:
        return {"items": [item]}
    next_state = _fit_state(
        {
            "notified_key": key,
            "last_seen_version": bound_utf8(norm_lat, 128),
        },
        max_state_bytes,
    )
    if next_state is None:
        return {"items": [item]}
    return {"items": [item], "state": next_state}
