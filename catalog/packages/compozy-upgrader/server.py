"""Newline-delimited JSON-RPC 2.0 stdio server for compozy-upgrader.

Only valid JSON-RPC lines are written to stdout. Diagnostics go to stderr.
"""

import copy
import json
import os
import signal
import sys
import threading
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

from process_io import CancelledError, RateLimitedError, terminate_proc
from release_check import poll_releases
from rpc_protocol import (
    CODE_NOT_INITIALIZED,
    CODE_RATE_LIMITED,
    CODE_SHUTDOWN_IN_PROGRESS,
    INITIALIZE_RESPONSE,
    MAX_LINE_BYTES,
    is_valid_id,
    make_error,
    make_result,
    parse_envelope,
    reject_json_constant,
    serialize_message,
    validate_initialize,
    validate_poll_params,
    validate_shutdown_params,
)


class _SignalExit(BaseException):
    """Raised by the process signal handler to unblock stdio reads cleanly."""


class UpgraderServer:
    """JSON-RPC dispatcher with worker-thread polling and cancellation."""

    def __init__(self):
        self.initialized = False
        self.shutting_down = False
        self.shutdown_seen = False
        self._lock = threading.Lock()
        self._write_lock = threading.Lock()
        self._active_polls = {}
        self._write_failed = False
        self._shutdown_deadline = None

    def _lifecycle_error(self, message_id):
        if self.shutting_down:
            return make_error(
                message_id, CODE_SHUTDOWN_IN_PROGRESS, "Shutdown in progress"
            )
        if not self.initialized:
            return make_error(
                message_id,
                CODE_NOT_INITIALIZED,
                "Not initialized",
                data={"allowed_methods": ["initialize"]},
            )
        return None

    def handle_message(self, msg):
        """Handle one parsed JSON-RPC message synchronously (used in tests)."""
        kind, payload = parse_envelope(msg)
        if kind == "error":
            return payload
        if kind == "ignore":
            return None
        if kind == "notify":
            method, raw_msg = payload
            return self._handle_notification(method, raw_msg)
        message_id, method, raw_msg = payload
        return self._dispatch_request(message_id, method, raw_msg)

    def _dispatch_request(self, message_id, method, raw_msg):
        if method == "initialize":
            return self._handle_initialize(message_id, raw_msg.get("params"))
        gate_err = self._lifecycle_error(message_id)
        if gate_err is not None:
            return gate_err
        if method == "health_check":
            return make_result(
                message_id, {"healthy": True, "message": "", "details": {}}
            )
        if method == "shutdown":
            return self._handle_shutdown(message_id, raw_msg)
        if method == "heartbeat/source_poll":
            params = raw_msg.get("params")
            err = validate_poll_params(message_id, params)
            if err is not None:
                return err
            return self._run_poll_sync(message_id, params)
        return make_error(message_id, -32601, "method not found: %s" % method)

    def handle_line(self, line):
        """Parse one stdio line and return a response dict, if any."""
        try:
            msg = json.loads(line, parse_constant=reject_json_constant)
        except (ValueError, TypeError, RecursionError):
            return make_error(None, -32700, "parse error")
        try:
            return self.handle_message(msg)
        except Exception as exc:
            if isinstance(msg, dict) and "id" not in msg:
                return None
            raw_id = msg.get("id") if isinstance(msg, dict) else None
            return make_error(
                raw_id if is_valid_id(raw_id) else None,
                -32603,
                "internal error: %s" % exc,
            )

    def _handle_notification(self, method, msg):
        if method == "shutdown":
            self.shutting_down = True
            self.shutdown_seen = True
            self._shutdown_deadline = time.monotonic() + 1.0
            self.cancel_all(deadline=self._shutdown_deadline)
        elif method == "$/cancelRequest":
            params = msg.get("params")
            if isinstance(params, dict) and is_valid_id(params.get("id")):
                self._cancel_poll(params["id"])
        return None

    def _handle_initialize(self, message_id, params):
        if self.shutting_down:
            return make_error(
                message_id, CODE_SHUTDOWN_IN_PROGRESS, "Shutdown in progress"
            )
        if self.initialized:
            return make_error(message_id, -32602, "already initialized")
        problem = validate_initialize(params)
        if problem:
            return make_error(message_id, -32602, problem)
        self.initialized = True
        return make_result(message_id, copy.deepcopy(INITIALIZE_RESPONSE))

    def _handle_shutdown(self, message_id, raw_msg):
        deadline_s, problem = validate_shutdown_params(raw_msg)
        if problem:
            return make_error(message_id, -32602, problem)
        self.shutting_down = True
        self.shutdown_seen = True
        self._shutdown_deadline = time.monotonic() + deadline_s
        self.cancel_all(deadline=self._shutdown_deadline)
        return make_result(message_id, {"acknowledged": True})

    def _run_poll_sync(
        self, message_id, params, cancel_event=None, register_proc=None
    ):
        try:
            if cancel_event is None and register_proc is None:
                return make_result(message_id, poll_releases(params))
            return make_result(
                message_id,
                poll_releases(
                    params,
                    cancel_event=cancel_event,
                    register_proc=register_proc,
                ),
            )
        except CancelledError:
            return None
        except RateLimitedError as exc:
            return make_error(
                message_id,
                CODE_RATE_LIMITED,
                str(exc),
                data={"code": "rate_limited"},
            )
        except ValueError as exc:
            return make_error(message_id, -32602, str(exc))
        except Exception as exc:
            return make_error(message_id, -32603, "poll failed: %s" % exc)

    def _cancel_poll(self, request_id):
        with self._lock:
            entry = self._active_polls.get(request_id)
            if entry is None:
                return
            entry["cancel"].set()
            proc = entry.get("proc")
        if proc is not None:
            terminate_proc(proc, timeout=0.5)

    def cancel_all(self, wait_seconds: float = 1.0, deadline=None):
        """Cancel active polls and terminate processes within one shared deadline."""
        end = deadline if deadline is not None else (time.monotonic() + max(0.0, wait_seconds))
        with self._lock:
            entries = list(self._active_polls.values())
            for entry in entries:
                entry["cancel"].set()
            procs = [e.get("proc") for e in entries if e.get("proc") is not None]
            threads = [e.get("thread") for e in entries if e.get("thread") is not None]
        for proc in procs:
            if proc.poll() is None:
                try:
                    proc.terminate()
                except OSError:
                    pass
        for proc in procs:
            terminate_proc(proc, timeout=max(0.0, end - time.monotonic()))
        for thread in threads:
            if thread is not threading.current_thread():
                rem = max(0.0, end - time.monotonic())
                thread.join(timeout=rem)

    def _write_response(self, out_stream, response) -> bool:
        if response is None:
            return True
        line = serialize_message(response) + "\n"
        with self._write_lock:
            try:
                out_stream.write(line)
                out_stream.flush()
                return True
            except Exception as exc:
                self._write_failed = True
                print("write failed: %s" % exc, file=sys.stderr)
                return False

    def _spawn_poll(self, message_id, params, out_stream) -> bool:
        cancel_event = threading.Event()
        entry = {"cancel": cancel_event, "proc": None, "thread": None}

        def register_proc(proc):
            with self._lock:
                entry["proc"] = proc
            if proc is not None and (cancel_event.is_set() or self.shutting_down):
                rem = (
                    max(0.0, self._shutdown_deadline - time.monotonic())
                    if self._shutdown_deadline is not None
                    else 0.5
                )
                terminate_proc(proc, timeout=rem)

        def worker():
            try:
                response = self._run_poll_sync(
                    message_id,
                    params,
                    cancel_event=cancel_event,
                    register_proc=register_proc,
                )
            finally:
                with self._lock:
                    if self._active_polls.get(message_id) is entry:
                        self._active_polls.pop(message_id, None)
            if response is None or cancel_event.is_set() or self.shutting_down:
                return
            self._write_response(out_stream, response)

        thread = threading.Thread(target=worker, daemon=True)
        entry["thread"] = thread
        with self._lock:
            if message_id in self._active_polls:
                return False
            self._active_polls[message_id] = entry
        thread.start()
        return True

    def _read_bounded_line(self, in_stream):
        line = in_stream.readline(MAX_LINE_BYTES + 1)
        if line == "":
            return None, False
        payload_bytes = len(line.rstrip("\r\n").encode("utf-8", errors="replace"))
        if payload_bytes > MAX_LINE_BYTES or (
            len(line) > MAX_LINE_BYTES and not line.endswith("\n")
        ):
            while line and not line.endswith("\n"):
                chunk = in_stream.readline(MAX_LINE_BYTES)
                if not chunk:
                    break
                line = chunk
            return "", True
        return line, False

    def serve(self, in_stream, out_stream):
        """Read JSON-RPC lines until shutdown, signal, or EOF. Returns exit code."""
        try:
            while not self.shutting_down:
                line, too_large = self._read_bounded_line(in_stream)
                if line is None:
                    break
                if too_large:
                    err = make_error(None, -32600, "request exceeds maximum size")
                    if not self._write_response(out_stream, err):
                        return 1
                    continue
                if not line.strip():
                    continue
                try:
                    msg = json.loads(line, parse_constant=reject_json_constant)
                except (ValueError, TypeError, RecursionError):
                    if not self._write_response(
                        out_stream, make_error(None, -32700, "parse error")
                    ):
                        return 1
                    continue
                kind, payload = parse_envelope(msg)
                if kind == "error":
                    if not self._write_response(out_stream, payload):
                        return 1
                    continue
                if kind == "ignore":
                    continue
                if kind == "notify":
                    method, raw_msg = payload
                    self._handle_notification(method, raw_msg)
                    if self.shutdown_seen:
                        break
                    continue
                message_id, method, raw_msg = payload
                if method == "heartbeat/source_poll":
                    gate_err = self._lifecycle_error(message_id)
                    if gate_err is not None:
                        if not self._write_response(out_stream, gate_err):
                            return 1
                        continue
                    params = raw_msg.get("params")
                    param_err = validate_poll_params(message_id, params)
                    if param_err is not None:
                        if not self._write_response(out_stream, param_err):
                            return 1
                        continue
                    if not self._spawn_poll(message_id, params, out_stream):
                        dup_err = make_error(
                            message_id, -32600, "duplicate active request id"
                        )
                        if not self._write_response(out_stream, dup_err):
                            return 1
                    continue
                try:
                    response = self._dispatch_request(message_id, method, raw_msg)
                except Exception as exc:
                    response = make_error(
                        message_id, -32603, "internal error: %s" % exc
                    )
                if not self._write_response(out_stream, response):
                    return 1
                if self.shutdown_seen or self._write_failed:
                    break
        except _SignalExit:
            self.shutting_down = True
        finally:
            if self._shutdown_deadline is not None:
                self.cancel_all(deadline=self._shutdown_deadline)
            else:
                self.cancel_all(wait_seconds=1.0)
        return 1 if self._write_failed else 0


def _configure_stdio():
    if hasattr(sys.stdin, "reconfigure"):
        sys.stdin.reconfigure(encoding="utf-8", errors="strict")
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8", newline="\n")
    if hasattr(sys.stderr, "reconfigure"):
        sys.stderr.reconfigure(encoding="utf-8", errors="replace")


def main():
    _configure_stdio()
    server = UpgraderServer()

    def _on_signal(signum, frame):
        server.shutting_down = True
        raise _SignalExit()

    try:
        signal.signal(signal.SIGTERM, _on_signal)
        signal.signal(signal.SIGINT, _on_signal)
    except Exception as exc:
        print("signal handler install failed: %s" % exc, file=sys.stderr)
    return server.serve(sys.stdin, sys.stdout)


if __name__ == "__main__":
    sys.exit(main())
