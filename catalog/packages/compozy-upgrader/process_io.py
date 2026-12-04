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

EXTENSION_VERSION = "0.1.3"
GITHUB_TIMEOUT = 5.0
MAX_REDIRECTS = 5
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
    """Check strict HTTPS URL validity, port parsing, and 2048-byte bound."""
    cleaned = (raw or "").strip()
    if not cleaned or len(cleaned.encode("utf-8")) > MAX_URL_BYTES:
        return False
    if any(ord(ch) < 0x20 or ord(ch) == 0x7F or ch.isspace() for ch in cleaned):
        return False
    try:
        parsed = urllib.parse.urlparse(cleaned)
        _ = parsed.port
    except ValueError:
        return False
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


def terminate_proc(proc, timeout: float = 1.0):
    """Terminate a child process within timeout, escalating to kill if needed."""
    if proc.poll() is not None:
        return
    budget = max(0.0, float(timeout))
    deadline = time.monotonic() + budget
    try:
        proc.terminate()
    except OSError:
        return
    wait_grace = min(0.5, max(0.0, deadline - time.monotonic()))
    if wait_grace > 0:
        try:
            proc.wait(timeout=wait_grace)
            return
        except subprocess.TimeoutExpired:
            pass
    if proc.poll() is None:
        try:
            proc.kill()
            rem = max(0.0, deadline - time.monotonic())
            if rem > 0:
                proc.wait(timeout=rem)
        except (OSError, subprocess.TimeoutExpired):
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
    """Deny non-HTTPS redirects, strip cross-origin auth, and avoid reading bodies."""

    def __init__(self, deadline=None, cancel_event=None):
        super().__init__()
        self._deadline = deadline
        self._cancel_event = cancel_event

    def redirect_request(self, req, fp, code, msg, headers, newurl):
        target = urllib.parse.urljoin(req.full_url, newurl)
        try:
            src = urllib.parse.urlparse(req.full_url)
            dst = urllib.parse.urlparse(target)
            src_port = src.port
            dst_port = dst.port
        except ValueError:
            raise urllib.error.HTTPError(
                target, code, "blocked malformed redirect", headers, fp
            )
        if dst.scheme != "https" or not dst.hostname:
            raise urllib.error.HTTPError(
                target, code, "blocked non-https redirect", headers, fp
            )
        new_req = super().redirect_request(req, fp, code, msg, headers, target)
        if new_req is None:
            return None
        same_origin = (
            src.scheme == dst.scheme
            and (src.hostname or "").lower() == (dst.hostname or "").lower()
            and src_port == dst_port
        )
        if not same_origin:
            new_req.remove_header("Authorization")
            new_req.unredirected_hdrs.pop("Authorization", None)
            new_req.headers.pop("Authorization", None)
        return new_req

    def http_error_302(self, req, fp, code, msg, headers):
        if "location" in headers:
            newurl = headers["location"]
        elif "uri" in headers:
            newurl = headers["uri"]
        else:
            return None
        if self._cancel_event is not None and self._cancel_event.is_set():
            fp.close()
            raise CancelledError("poll cancelled")
        if self._deadline is not None:
            rem = self._deadline - time.monotonic()
            if rem <= 0:
                fp.close()
                raise TimeoutError("metadata fetch deadline expired")
        else:
            rem = GITHUB_TIMEOUT
        visited = getattr(req, "redirect_dict", None) or {}
        if sum(visited.values()) >= MAX_REDIRECTS:
            fp.close()
            raise urllib.error.HTTPError(req.full_url, code, "too many redirects", headers, fp)
        try:
            new_req = self.redirect_request(req, fp, code, msg, headers, newurl)
        finally:
            fp.close()
        if new_req is None:
            return None
        visited = dict(visited)
        visited[new_req.full_url] = visited.get(new_req.full_url, 0) + 1
        new_req.redirect_dict = visited
        return self.parent.open(new_req, timeout=max(0.05, rem))

    http_error_301 = http_error_303 = http_error_307 = http_error_308 = http_error_302


def _read_bounded_http_body(response, deadline=None, cancel_event=None):
    chunks = []
    total = 0
    while True:
        if cancel_event is not None and cancel_event.is_set():
            raise CancelledError("poll cancelled")
        if deadline is not None and time.monotonic() >= deadline:
            raise TimeoutError("metadata read deadline expired")
        step = min(16384, MAX_GITHUB_RESPONSE_BYTES + 1 - total)
        chunk = response.read(step)
        if not chunk:
            break
        chunks.append(chunk)
        total += len(chunk)
        if total > MAX_GITHUB_RESPONSE_BYTES:
            return None
    if not chunks:
        return b""
    return (b"" if isinstance(chunks[0], bytes) else "").join(chunks)


def _parse_bounded_json_response(response, deadline=None, cancel_event=None):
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
        raw = _read_bounded_http_body(response, deadline=deadline, cancel_event=cancel_event)
        if raw is None:
            return None
        text = raw.decode("utf-8", errors="replace") if isinstance(raw, bytes) else raw
        return json.loads(text)
    return None


def _open_with_deadline(url, headers, deadline, cancel_event):
    result_box = []
    err_box = []
    done = threading.Event()
    resp_holder = []

    def worker():
        try:
            rem = max(0.05, deadline - time.monotonic())
            req = urllib.request.Request(url, headers=headers, method="GET")
            handler = SafeGitHubRedirectHandler(deadline=deadline, cancel_event=cancel_event)
            opener = urllib.request.build_opener(handler)
            with opener.open(req, timeout=rem) as resp:
                resp_holder.append(resp)
                payload = _parse_bounded_json_response(
                    resp, deadline=deadline, cancel_event=cancel_event
                )
            result_box.append(payload)
        except Exception as exc:
            err_box.append(exc)
        finally:
            done.set()

    thread = threading.Thread(target=worker, daemon=True)
    thread.start()
    while not done.is_set():
        if cancel_event is not None and cancel_event.is_set():
            for resp in list(resp_holder):
                try:
                    resp.close()
                except Exception:
                    pass
            raise CancelledError("poll cancelled")
        rem = deadline - time.monotonic()
        if rem <= 0:
            for resp in list(resp_holder):
                try:
                    resp.close()
                except Exception:
                    pass
            return None
        step = min(0.05, rem)
        if cancel_event is not None:
            cancel_event.wait(step)
        else:
            done.wait(step)
    if err_box:
        if isinstance(err_box[0], CancelledError):
            raise err_box[0]
        return None
    return result_box[0] if result_box else None


def fetch_release_metadata(
    tag: str, http_get=None, timeout: float = GITHUB_TIMEOUT, cancel_event=None
) -> dict:
    """Fetch GitHub release metadata under one deadline; degrade gracefully."""
    if cancel_event is not None and cancel_event.is_set():
        raise CancelledError("poll cancelled")
    if timeout <= 0:
        return empty_metadata()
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
        deadline = time.monotonic() + float(timeout)
        if http_get is not None:
            payload = _parse_bounded_json_response(
                http_get(url, headers=headers, timeout=timeout),
                deadline=deadline,
                cancel_event=cancel_event,
            )
        else:
            payload = _open_with_deadline(url, headers, deadline, cancel_event)
        if not isinstance(payload, dict):
            return empty_metadata()
        return {
            "published_at": str(payload.get("published_at") or ""),
            "title": str(payload.get("name") or payload.get("title") or ""),
        }
    except CancelledError:
        raise
    except Exception:
        return empty_metadata()
