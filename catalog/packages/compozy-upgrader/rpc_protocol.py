"""JSON-RPC 2.0 protocol helpers and schema validation for compozy-upgrader."""

import json
import math

from process_io import bound_utf8

EXTENSION_NAME = "compozy-upgrader"
EXTENSION_VERSION = "0.1.4"
PROTOCOL_VERSION = "1"
MAX_LINE_BYTES = 1024 * 1024
MAX_JSON_DEPTH = 64
MAX_SHUTDOWN_DEADLINE_MS = 86_400_000

CODE_NOT_INITIALIZED = -32003
CODE_SHUTDOWN_IN_PROGRESS = -32004
CODE_RATE_LIMITED = -32000

INITIALIZE_RESPONSE = {
    "protocol_version": "1",
    "extension_info": {
        "name": "compozy-upgrader",
        "version": "0.1.4",
        "sdk_name": "compozy-upgrader-python",
        "sdk_version": "0.1.4",
    },
    "accepted_capabilities": {
        "provides": ["heartbeat.source"],
        "permissions": [],
    },
    "implemented_methods": [
        "initialize",
        "health_check",
        "shutdown",
        "heartbeat/source_poll",
    ],
    "supported_hook_events": [],
    "heartbeat_source_kinds": [
        {
            "kind": "releases",
            "title": "CompozyOS Releases",
            "description": (
                "Checks for newer CompozyOS releases with zero tokens "
                "while up to date."
            ),
            "params_schema": {
                "type": "object",
                "additionalProperties": False,
                "properties": {
                    "force": {"type": "boolean"},
                    "fetch_github_release": {"type": "boolean"},
                },
            },
        }
    ],
    "supports": {
        "health_check": True,
    },
}

_REQUIRED_RUNTIME_FIELDS = (
    "health_check_interval_ms",
    "health_check_timeout_ms",
    "shutdown_timeout_ms",
    "default_hook_timeout_ms",
)


def reject_json_constant(value):
    raise ValueError("non-standard JSON constant: %s" % value)


def parse_line(line):
    """Enforce the same depth limit on every Python version."""
    depth = 0
    quoted = False
    escaped = False
    for char in line:
        if quoted:
            if escaped:
                escaped = False
            elif char == "\\":
                escaped = True
            elif char == '"':
                quoted = False
        elif char == '"':
            quoted = True
        elif char in "[{":
            depth += 1
            if depth > MAX_JSON_DEPTH:
                raise ValueError("JSON depth exceeds the limit")
        elif char in "]}":
            depth -= 1
            if depth < 0:
                raise ValueError("unexpected closing bracket")
    return json.loads(line, parse_constant=reject_json_constant)


def is_valid_id(value) -> bool:
    if isinstance(value, bool):
        return False
    if isinstance(value, int):
        return True
    if isinstance(value, str):
        return bool(value)
    return False


def is_positive_finite(value) -> bool:
    if isinstance(value, bool) or not isinstance(value, (int, float)):
        return False
    if isinstance(value, int):
        return value > 0
    return math.isfinite(value) and value > 0


def make_error(message_id, code, message, data=None):
    err = {"code": code, "message": bound_utf8(str(message), 500)}
    if data is not None:
        err["data"] = data
    return {"jsonrpc": "2.0", "id": message_id, "error": err}


def make_result(message_id, payload):
    return {"jsonrpc": "2.0", "id": message_id, "result": payload}


def serialize_message(payload) -> str:
    return json.dumps(payload, separators=(",", ":"), allow_nan=False)


def parse_envelope(msg):
    """Return (kind, value): 'error', 'ignore', 'notify', or 'request'."""
    if not isinstance(msg, dict):
        return "error", make_error(None, -32600, "invalid request")
    has_id = "id" in msg
    raw_id = msg.get("id")
    valid_id = is_valid_id(raw_id) if has_id else False
    resp_id = raw_id if valid_id else None
    if msg.get("jsonrpc") != "2.0":
        return "error", make_error(resp_id, -32600, "invalid request")
    if "method" not in msg:
        if "result" in msg or "error" in msg:
            return "ignore", None
        return "error", make_error(resp_id, -32600, "invalid request")
    method = msg.get("method")
    if not has_id:
        if not isinstance(method, str) or not method.strip():
            return "ignore", None
        return "notify", (method, msg)
    if not valid_id:
        return "error", make_error(None, -32600, "invalid request id")
    if not isinstance(method, str) or not method.strip():
        return "error", make_error(raw_id, -32600, "invalid method")
    return "request", (raw_id, method, msg)


def validate_initialize(params) -> str:
    if not isinstance(params, dict):
        return "params must be an object"
    proto = params.get("protocol_version")
    if not isinstance(proto, str) or not proto.strip():
        return "protocol_version must be a non-empty string"
    supported = params.get("supported_protocol_versions")
    if supported is not None:
        if not isinstance(supported, list) or PROTOCOL_VERSION not in supported:
            return "protocol version 1 is not supported"
    elif proto != PROTOCOL_VERSION:
        return "unsupported protocol_version"
    nonce = params.get("session_nonce")
    if not isinstance(nonce, str) or not nonce.strip():
        return "session_nonce must be a non-empty string"
    extension = params.get("extension")
    if not isinstance(extension, dict):
        return "extension must be an object"
    ext_name = extension.get("name")
    ext_ver = extension.get("version")
    if not isinstance(ext_name, str) or not ext_name.strip():
        return "extension.name must be a non-empty string"
    if not isinstance(ext_ver, str) or not ext_ver.strip():
        return "extension.version must be a non-empty string"
    capabilities = params.get("capabilities")
    if not isinstance(capabilities, dict):
        return "capabilities must be an object"
    provides = capabilities.get("provides")
    if not isinstance(provides, list) or "heartbeat.source" not in provides:
        return "capabilities.provides must include heartbeat.source"
    runtime = params.get("runtime")
    if not isinstance(runtime, dict):
        return "runtime must be an object"
    for field in _REQUIRED_RUNTIME_FIELDS:
        if not is_positive_finite(runtime.get(field)):
            return "runtime.%s must be greater than zero" % field
    return ""


def validate_shutdown_params(raw_msg):
    """Return (deadline_seconds, error_message)."""
    deadline_s = 1.0
    if "params" not in raw_msg or raw_msg["params"] is None:
        return deadline_s, ""
    params = raw_msg["params"]
    if not isinstance(params, dict):
        return deadline_s, "params must be an object"
    if "reason" in params and params["reason"] is not None:
        if not isinstance(params["reason"], str):
            return deadline_s, "reason must be a string"
    if "deadline_ms" in params and params["deadline_ms"] is not None:
        val = params["deadline_ms"]
        if not is_positive_finite(val):
            return deadline_s, "deadline_ms must be greater than zero"
        if val > MAX_SHUTDOWN_DEADLINE_MS:
            return deadline_s, "deadline_ms exceeds supported duration"
        deadline_s = min(val / 1000.0, 2.0)
    return deadline_s, ""


def validate_poll_params(message_id, params):
    if not isinstance(params, dict):
        return make_error(message_id, -32602, "params must be an object")
    if params.get("kind") != "releases":
        return make_error(message_id, -32602, "unsupported heartbeat kind")
    return None
