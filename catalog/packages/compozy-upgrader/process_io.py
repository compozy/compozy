"""Bounded subprocess execution, HTTP metadata fetching, and string helpers."""

import json
import os
import re
import shutil
import subprocess
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
from types import SimpleNamespace

EXTENSION_VERSION = "0.1.1"
GITHUB_TIMEOUT = 10
MAX_URL_BYTES = 2048
MAX_GITHUB_RESPONSE_BYTES = 256 * 1024
MAX_SUBPROCESS_OUTPUT_BYTES = 1024 * 1024

_KEY_FIRST_RE = re.compile(r"[A-Za-z0-9]")
_KEY_REST_RE = re.compile(r"[^A-Za-z0-9._:/#@+\-]")


class RateLimitedError(RuntimeError):
    """Raised when the upstream release check reports a rate limit."""


class CancelledError(RuntimeError):
    """Raised when an active poll is cancelled via $/cancelRequest or signal."""


def normalize_version(version: str) -> str:
    """Strip whitespace and one leading v/V prefix."""
    text = (version or "").strip()
    if text[:1] in ("v", "V"):
        text = text[1:].strip()
    return text


def sanitize_item_key(raw: str) -> str:
    """Return a key matching ^[A-Za-z0-9][A-Za-z0-9._:/#@+-]{0,199}$."""
    text = _KEY_REST_RE.sub("-", str(raw or "").strip())
    if not text:
        return "item"
    if not _KEY_FIRST_RE.match(text[:1]):
        text = "k" + text
    return text[:200]


def bound_utf8(text: str, max_bytes: int) -> str:
    """Truncate text to max_bytes of UTF-8 without splitting characters."""
    if max_bytes <= 0:
        return ""
    data = (text or "").encode("utf-8")[:max_bytes]
    while data:
        try:
            return data.decode("utf-8")
        except UnicodeDecodeError:
            data = data[:-1]
    return ""


def resolve_compozy_bin() -> str:
    """Return the compozy executable path from env or PATH."""
    env_bin = os.environ.get("COMPOZY_BIN", "").strip()
    if env_bin:
        return env_bin
    return shutil.which("compozy") or "compozy"


def is_valid_https_url(raw: str) -> bool:
    """Check strict HTTPS URL validity and CompozyOS 2048-byte bound."""
    cleaned = (raw or "").strip()
    if not cleaned or len(cleaned.encode("utf-8")) > MAX_URL_BYTES:
        return False
    if any(ord(ch) < 0x20 or ord(ch) == 0x7F or ch.isspace() for ch in cleaned):
        return False
    parsed = urllib.parse.urlparse(cleaned)
    return parsed.scheme == "https" and bool(parsed.hostname)


def _read_bounded_stream(stream, limit: int, box: list):
    try:
        chunks = []
        total = 0
        while True:
            chunk = stream.read(min(65536, limit + 1 - total))
            if not chunk:
                break
            chunks.append(chunk)
            total += len(chunk)
            if total > limit:
                box.append(True)
                break
        box.append(b"".join(chunks))
    finally:
        try:
            stream.close()
        except Exception:
            pass


def terminate_proc(proc):
    """Terminate a child process gracefully, escalating to kill if needed."""
    if proc.poll() is not None:
        return
    try:
        proc.terminate()
    except OSError:
        return
    try:
        proc.wait(timeout=1.0)
    except subprocess.TimeoutExpired:
        try:
            proc.kill()
            proc.wait(timeout=1.0)
        except OSError:
            pass


def default_runner(cmd, timeout, cancel_event=None, register_proc=None):
    """Run a subprocess with bounded output capture and cancellation support."""
    if cancel_event is not None and cancel_event.is_set():
        raise CancelledError("poll cancelled")
    proc = subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    if register_proc is not None:
        register_proc(proc)
    out_box = []
    err_box = []
    t_out = threading.Thread(
        target=_read_bounded_stream,
        args=(proc.stdout, MAX_SUBPROCESS_OUTPUT_BYTES, out_box),
        daemon=True,
    )
    t_err = threading.Thread(
        target=_read_bounded_stream,
        args=(proc.stderr, MAX_SUBPROCESS_OUTPUT_BYTES, err_box),
        daemon=True,
    )
    t_out.start()
    t_err.start()
    deadline = time.monotonic() + max(0.05, float(timeout))
    try:
        while proc.poll() is None:
            if cancel_event is not None and cancel_event.is_set():
                terminate_proc(proc)
                raise CancelledError("poll cancelled")
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                terminate_proc(proc)
                raise subprocess.TimeoutExpired(cmd, timeout)
            step = min(0.05, remaining)
            if cancel_event is not None:
                cancel_event.wait(step)
            else:
                time.sleep(step)
    finally:
        if register_proc is not None:
            register_proc(None)
        t_out.join(timeout=1.0)
        t_err.join(timeout=1.0)
    if any(item is True for item in out_box):
        raise RuntimeError("subprocess stdout exceeded size limit")
    raw_out = next((item for item in out_box if isinstance(item, bytes)), b"")
    raw_err = next((item for item in err_box if isinstance(item, bytes)), b"")
    return SimpleNamespace(
        returncode=proc.returncode,
        stdout=raw_out.decode("utf-8", errors="replace"),
        stderr=raw_err.decode("utf-8", errors="replace"),
    )


def invoke_runner(runner, cmd, timeout, cancel_event=None, register_proc=None):
    """Invoke either the bounded default runner or an injected test runner."""
    if cancel_event is not None and cancel_event.is_set():
        raise CancelledError("poll cancelled")
    if runner is None:
        return default_runner(
            cmd,
            timeout=timeout,
            cancel_event=cancel_event,
            register_proc=register_proc,
        )
    return runner(cmd, timeout=timeout)


def empty_metadata() -> dict:
    return {"published_at": "", "title": ""}


def _github_tag(version: str) -> str:
    clean = normalize_version(version)
    return ("v" + clean) if clean else ""


class SafeGitHubRedirectHandler(urllib.request.HTTPRedirectHandler):
    """Deny non-HTTPS redirects and strip Authorization across origins."""

    def redirect_request(self, req, fp, code, msg, headers, newurl):
        target = urllib.parse.urljoin(req.full_url, newurl)
        src = urllib.parse.urlparse(req.full_url)
        dst = urllib.parse.urlparse(target)
        if dst.scheme != "https" or not dst.hostname:
            raise urllib.error.HTTPError(
                target, code, "blocked non-https redirect", headers, fp
            )
        new_req = super().redirect_request(req, fp, code, msg, headers, newurl)
        if new_req is None:
            return None
        same_origin = (
            src.scheme == dst.scheme
            and (src.hostname or "").lower() == (dst.hostname or "").lower()
            and src.port == dst.port
        )
        if not same_origin:
            new_req.remove_header("Authorization")
            new_req.unredirected_hdrs.pop("Authorization", None)
            new_req.headers.pop("Authorization", None)
        return new_req


def _parse_bounded_json_response(response):
    if isinstance(response, dict):
        return response
    if isinstance(response, bytes):
        if len(response) > MAX_GITHUB_RESPONSE_BYTES:
            return None
        return json.loads(response.decode("utf-8", errors="replace"))
    if isinstance(response, str):
        if len(response.encode("utf-8")) > MAX_GITHUB_RESPONSE_BYTES:
            return None
        return json.loads(response)
    if hasattr(response, "read"):
        raw = response.read(MAX_GITHUB_RESPONSE_BYTES + 1)
        if len(raw) > MAX_GITHUB_RESPONSE_BYTES:
            return None
        text = raw.decode("utf-8", errors="replace") if isinstance(raw, bytes) else raw
        return json.loads(text)
    return None


def fetch_release_metadata(tag: str, http_get=None) -> dict:
    """Fetch GitHub release metadata; degrade gracefully on any failure."""
    try:
        clean_tag = _github_tag(tag)
        if not clean_tag:
            return empty_metadata()
        url = (
            "https://api.github.com/repos/compozy/compozy/releases/tags/"
            + urllib.parse.quote(clean_tag, safe="")
        )
        headers = {
            "Accept": "application/vnd.github+json",
            "User-Agent": "compozy-upgrader/" + EXTENSION_VERSION,
        }
        token = os.environ.get("GITHUB_TOKEN", "").strip()
        if token:
            headers["Authorization"] = "Bearer " + token
        if http_get is not None:
            payload = _parse_bounded_json_response(
                http_get(url, headers=headers, timeout=GITHUB_TIMEOUT)
            )
        else:
            request = urllib.request.Request(url, headers=headers, method="GET")
            opener = urllib.request.build_opener(SafeGitHubRedirectHandler())
            with opener.open(request, timeout=GITHUB_TIMEOUT) as response:
                payload = _parse_bounded_json_response(response)
        if not isinstance(payload, dict):
            return empty_metadata()
        return {
            "published_at": str(payload.get("published_at") or ""),
            "title": str(payload.get("name") or payload.get("title") or ""),
        }
    except Exception:
        return empty_metadata()
