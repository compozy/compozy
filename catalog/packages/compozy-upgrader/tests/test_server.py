"""Protocol, lifecycle, concurrency, cancellation, and signal tests for server.py."""

import io
import json
import os
import queue
import signal
import subprocess
import sys
import threading
import time
import unittest
from unittest import mock

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, ROOT)

from process_io import CancelledError, RateLimitedError  # noqa: E402
from rpc_protocol import (  # noqa: E402
    CODE_NOT_INITIALIZED,
    CODE_RATE_LIMITED,
    CODE_SHUTDOWN_IN_PROGRESS,
    MAX_LINE_BYTES,
)
from server import UpgraderServer  # noqa: E402
import server as server_mod  # noqa: E402


def _init_params(**over):
    params = {
        "protocol_version": "1",
        "supported_protocol_versions": ["1"],
        "session_nonce": "nonce-1",
        "extension": {"name": "compozy-upgrader", "version": "0.1.3"},
        "capabilities": {"provides": ["heartbeat.source"], "granted_permissions": []},
        "runtime": {
            "health_check_interval_ms": 30000,
            "health_check_timeout_ms": 5000,
            "shutdown_timeout_ms": 10000,
            "default_hook_timeout_ms": 5000,
        },
    }
    params.update(over)
    return params


def _req(i, method, params=None):
    msg = {"jsonrpc": "2.0", "id": i, "method": method}
    if params is not None:
        msg["params"] = params
    return msg


def _start_line_queue(stream):
    q = queue.Queue()
    def _pump():
        try:
            while True:
                line = stream.readline()
                if line == "":
                    q.put(None)
                    return
                q.put(line)
        except Exception:
            q.put(None)
    threading.Thread(target=_pump, daemon=True).start()
    return q


def _read_reply(test_case, q, expected_id, timeout=3.0):
    try:
        line = q.get(timeout=timeout)
    except queue.Empty:
        test_case.fail("timed out waiting for reply to request id %r" % (expected_id,))
    if line is None:
        test_case.fail("EOF while waiting for reply to request id %r" % (expected_id,))
    msg = json.loads(line)
    test_case.assertEqual(msg.get("id"), expected_id)
    return msg


class TestServerProtocol(unittest.TestCase):
    def test_preinit_returns_32003_for_all_methods(self):
        srv = UpgraderServer()
        for msg in (
            _req(1, "health_check"),
            _req(2, "heartbeat/source_poll", {"kind": "releases"}),
            _req(3, "shutdown"),
            _req(4, "unknown_method"),
        ):
            res = srv.handle_message(msg)
            self.assertEqual(res["error"]["code"], CODE_NOT_INITIALIZED)
            self.assertEqual(res["error"]["data"], {"allowed_methods": ["initialize"]})

    def test_post_shutdown_returns_32004(self):
        srv = UpgraderServer()
        srv.handle_message(_req(1, "initialize", _init_params()))
        shut = srv.handle_message(_req(2, "shutdown", {"reason": "done", "deadline_ms": 100}))
        self.assertEqual(shut["result"], {"acknowledged": True})
        for msg in (
            _req(3, "health_check"),
            _req(4, "heartbeat/source_poll", {"kind": "releases"}),
            _req(5, "initialize", _init_params()),
        ):
            res = srv.handle_message(msg)
            self.assertEqual(res["error"]["code"], CODE_SHUTDOWN_IN_PROGRESS)

    def test_initialize_negotiates_and_rejects_bad_and_huge_ints(self):
        srv = UpgraderServer()
        ok = srv.handle_message(_req(1, "initialize", _init_params(
            protocol_version="2", supported_protocol_versions=["2", "1"]
        )))
        self.assertEqual(ok["result"]["protocol_version"], "1")
        for bad in (
            {"protocol_version": "2", "supported_protocol_versions": ["2"]},
            {"session_nonce": "   "},
            {"extension": {"name": "   ", "version": "0.1.3"}},
            {"capabilities": {"provides": []}},
            {"runtime": {"health_check_interval_ms": 0,
                         "health_check_timeout_ms": 5000,
                         "shutdown_timeout_ms": 10000,
                         "default_hook_timeout_ms": 5000}},
            {"runtime": {"health_check_interval_ms": float("nan"),
                         "health_check_timeout_ms": 5000,
                         "shutdown_timeout_ms": 10000,
                         "default_hook_timeout_ms": 5000}},
        ):
            res = UpgraderServer().handle_message(_req(1, "initialize", _init_params(**bad)))
            self.assertEqual(res["error"]["code"], -32602)
        dup = srv.handle_message(_req(2, "initialize", _init_params()))
        self.assertEqual(dup["error"]["code"], -32602)
        self.assertEqual(srv.handle_message(_req(3, "nope"))["error"]["code"], -32601)
        bad_kind = srv.handle_message(_req(4, "heartbeat/source_poll", {"kind": "other"}))
        self.assertEqual(bad_kind["error"]["code"], -32602)

    def test_shutdown_param_validation(self):
        for bad in ("bad", {"deadline_ms": 0}, {"deadline_ms": -5},
                    {"deadline_ms": True}, {"deadline_ms": 10**12},
                    {"reason": 123}):
            with self.subTest(bad=bad):
                srv = UpgraderServer()
                srv.handle_message(_req(1, "initialize", _init_params()))
                res = srv.handle_message(_req(2, "shutdown", bad))
                self.assertEqual(res["error"]["code"], -32602)
                self.assertFalse(srv.shutting_down)

    def test_oversized_integer_duration_rejected_cleanly_in_serve(self):
        srv = UpgraderServer()
        huge = 10 ** 400
        lines = [
            json.dumps(_req(1, "initialize", _init_params())),
            '{"jsonrpc":"2.0","id":2,"method":"shutdown","params":{"deadline_ms":%d}}' % huge,
            json.dumps(_req(3, "health_check")),
            json.dumps(_req(4, "shutdown", {"deadline_ms": 100})),
        ]
        out = io.StringIO()
        code = srv.serve(io.StringIO("\n".join(lines) + "\n"), out)
        self.assertEqual(code, 0)
        resps = [json.loads(line) for line in out.getvalue().strip().split("\n")]
        self.assertEqual(resps[1]["id"], 2)
        self.assertEqual(resps[1]["error"]["code"], -32602)
        self.assertTrue(resps[2]["result"]["healthy"])
        self.assertTrue(resps[3]["result"]["acknowledged"])

    def test_depth_limit_counts_containers_only(self):
        srv = UpgraderServer()
        self.assertEqual(srv.handle_line("[" * 64 + "]" * 64)["error"]["code"], -32600)
        self.assertEqual(srv.handle_line("[" * 65 + "]" * 65)["error"]["code"], -32700)
        request = _req(1, "initialize", _init_params())
        request["id"] = '["\\' * 100
        self.assertEqual(srv.handle_line(json.dumps(request))["id"], request["id"])

    def test_deep_json_nesting_keeps_serve_alive(self):
        srv = UpgraderServer()
        nested = "[" * 50000 + "]" * 50000
        lines = [
            nested,
            json.dumps(_req(1, "initialize", _init_params())),
            json.dumps(_req(2, "shutdown", {"deadline_ms": 100})),
        ]
        out = io.StringIO()
        code = srv.serve(io.StringIO("\n".join(lines) + "\n"), out)
        self.assertEqual(code, 0)
        resps = [json.loads(line) for line in out.getvalue().strip().split("\n")]
        self.assertEqual(resps[0]["error"]["code"], -32700)
        self.assertEqual(resps[1]["id"], 1)
        self.assertEqual(resps[1]["result"]["protocol_version"], "1")
        self.assertTrue(resps[2]["result"]["acknowledged"])

    def test_strict_jsonrpc_envelope_and_rate_limit_and_oversized_line(self):
        srv = UpgraderServer()
        self.assertEqual(srv.handle_line("{bad")["error"]["code"], -32700)
        self.assertEqual(
            srv.handle_line('{"jsonrpc":"2.0","id":1,"method":"x","params":NaN}')["error"]["code"],
            -32700,
        )
        for line in (
            "[]",
            '{"id":1,"method":"health_check"}',
            '{"jsonrpc":"2.0","id":1}',
            '{"jsonrpc":"2.0","id":true,"method":"health_check"}',
            '{"jsonrpc":"2.0","id":"","method":"health_check"}',
            '{"jsonrpc":"2.0","id":1,"method":""}',
        ):
            self.assertEqual(srv.handle_line(line)["error"]["code"], -32600)
        self.assertIsNone(srv.handle_line('{"jsonrpc":"2.0","id":1,"result":{}}'))
        srv.handle_message(_req(1, "initialize", _init_params()))
        with mock.patch.object(
            server_mod, "poll_releases", side_effect=RateLimitedError("429")
        ):
            res = srv.handle_message(_req(2, "heartbeat/source_poll", {"kind": "releases"}))
        self.assertEqual(res["error"]["code"], CODE_RATE_LIMITED)
        self.assertEqual(res["error"]["data"], {"code": "rate_limited"})
        out = io.StringIO()
        UpgraderServer().serve(io.StringIO("x" * (MAX_LINE_BYTES + 128) + "\n"), out)
        self.assertEqual(json.loads(out.getvalue().strip())["error"]["code"], -32600)


class TestServerConcurrencyAndSignals(unittest.TestCase):
    def test_health_check_duplicate_id_and_cancel_during_slow_poll(self):
        started = threading.Event()
        cancelled = threading.Event()

        def slow_poll(params, cancel_event=None, register_proc=None):
            started.set()
            if cancel_event.wait(5.0):
                cancelled.set()
                raise CancelledError("cancelled")
            return {"items": []}

        r_fd, w_fd = os.pipe()
        in_stream = os.fdopen(r_fd, "r", encoding="utf-8")
        writer = os.fdopen(w_fd, "w", encoding="utf-8")
        out_r, out_w = os.pipe()
        out_reader = os.fdopen(out_r, "r", encoding="utf-8")
        out_stream = os.fdopen(out_w, "w", encoding="utf-8")
        out_q = _start_line_queue(out_reader)

        srv = UpgraderServer()
        with mock.patch.object(server_mod, "poll_releases", side_effect=slow_poll):
            t = threading.Thread(target=srv.serve, args=(in_stream, out_stream))
            t.start()
            try:
                writer.write(json.dumps(_req(1, "initialize", _init_params())) + "\n")
                writer.flush()
                _read_reply(self, out_q, 1)

                writer.write(json.dumps(_req(2, "heartbeat/source_poll", {"kind": "releases"})) + "\n")
                writer.flush()
                self.assertTrue(started.wait(2.0))

                # Duplicate active request ID is rejected without replacing worker 2
                writer.write(json.dumps(_req(2, "heartbeat/source_poll", {"kind": "releases"})) + "\n")
                writer.flush()
                dup_resp = _read_reply(self, out_q, 2)
                self.assertEqual(dup_resp["error"]["code"], -32600)

                writer.write(json.dumps(_req(3, "health_check")) + "\n")
                writer.flush()
                hc_resp = _read_reply(self, out_q, 3)
                self.assertTrue(hc_resp["result"]["healthy"])

                writer.write(json.dumps({
                    "jsonrpc": "2.0", "method": "$/cancelRequest", "params": {"id": 2}
                }) + "\n")
                writer.flush()
                self.assertTrue(cancelled.wait(2.0))

                writer.write(json.dumps(_req(4, "shutdown", {"deadline_ms": 200})) + "\n")
                writer.flush()
                shut_resp = _read_reply(self, out_q, 4)
                self.assertTrue(shut_resp["result"]["acknowledged"])
            finally:
                writer.close()
                t.join(timeout=5.0)
                in_stream.close()
                out_stream.close()
                self.assertIsNone(out_q.get(timeout=2.0))
                out_reader.close()

    def test_shutdown_shares_one_deadline_across_multiple_polls(self):
        both_started = threading.Barrier(3)
        release = threading.Event()

        def stubborn_poll(params, cancel_event=None, register_proc=None):
            both_started.wait(timeout=3.0)
            release.wait(timeout=3.0)
            return {"items": []}

        r_fd, w_fd = os.pipe()
        in_stream = os.fdopen(r_fd, "r", encoding="utf-8")
        writer = os.fdopen(w_fd, "w", encoding="utf-8")
        out_r, out_w = os.pipe()
        out_reader = os.fdopen(out_r, "r", encoding="utf-8")
        out_stream = os.fdopen(out_w, "w", encoding="utf-8")
        out_q = _start_line_queue(out_reader)

        srv = UpgraderServer()
        with mock.patch.object(server_mod, "poll_releases", side_effect=stubborn_poll):
            t = threading.Thread(target=srv.serve, args=(in_stream, out_stream))
            t.start()
            try:
                writer.write(json.dumps(_req(1, "initialize", _init_params())) + "\n")
                writer.flush()
                _read_reply(self, out_q, 1)
                writer.write(json.dumps(_req(10, "heartbeat/source_poll", {"kind": "releases"})) + "\n")
                writer.write(json.dumps(_req(11, "heartbeat/source_poll", {"kind": "releases"})) + "\n")
                writer.flush()
                both_started.wait(timeout=3.0)
                t0 = time.monotonic()
                writer.write(json.dumps(_req(12, "shutdown", {"deadline_ms": 100})) + "\n")
                writer.flush()
                _read_reply(self, out_q, 12, timeout=2.0)
                t.join(timeout=2.0)
                elapsed = time.monotonic() - t0
                self.assertLess(elapsed, 0.5)
            finally:
                release.set()
                writer.close()
                t.join(timeout=3.0)
                in_stream.close()
                out_stream.close()
                out_reader.close()

    def test_stdio_smoke_clean_stderr_and_compact_json(self):
        proc = subprocess.Popen(
            [sys.executable, "-I", os.path.join(ROOT, "server.py")],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE,
            stderr=subprocess.PIPE, text=True, encoding="utf-8",
        )
        lines = [
            json.dumps(_req(1, "initialize", _init_params())),
            json.dumps(_req(2, "health_check")),
            json.dumps(_req(3, "shutdown", {"reason": "test", "deadline_ms": 500})),
        ]
        out, err = proc.communicate("\n".join(lines) + "\n", timeout=15)
        self.assertEqual(err, "")
        self.assertEqual(proc.returncode, 0)
        raw_lines = out.strip().split("\n")
        self.assertEqual(len(raw_lines), 3)
        self.assertNotIn(": ", raw_lines[1])

    def test_sigterm_exits_cleanly(self):
        proc = subprocess.Popen(
            [sys.executable, "-I", os.path.join(ROOT, "server.py")],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE,
            stderr=subprocess.PIPE, text=True, encoding="utf-8",
        )
        out_q = _start_line_queue(proc.stdout)
        try:
            proc.stdin.write(json.dumps(_req(1, "initialize", _init_params())) + "\n")
            proc.stdin.flush()
            _read_reply(self, out_q, 1, timeout=5.0)
            proc.send_signal(signal.SIGTERM)
            rc = proc.wait(timeout=5)
            err = proc.stderr.read()
        finally:
            if proc.poll() is None:
                proc.kill()
                proc.wait(timeout=5)
            proc.stdin.close()
            proc.stdout.close()
            proc.stderr.close()
        self.assertEqual(rc, 0)
        self.assertEqual(err, "")


if __name__ == "__main__":
    unittest.main()
