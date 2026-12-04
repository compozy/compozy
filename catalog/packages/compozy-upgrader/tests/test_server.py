"""Protocol, lifecycle, concurrency, cancellation, and signal tests for server.py."""

import io
import json
import os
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
        "extension": {"name": "compozy-upgrader", "version": "0.1.1"},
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


class TestServerProtocol(unittest.TestCase):
    def test_preinit_returns_32003_for_all_methods(self):
        srv = UpgraderServer()
        for idx, msg in enumerate((
            _req(1, "health_check"),
            _req(2, "heartbeat/source_poll", {"kind": "releases"}),
            _req(3, "shutdown"),
            _req(4, "unknown_method"),
        ), start=1):
            with self.subTest(idx=idx, method=msg["method"]):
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

    def test_initialize_negotiates_v1_from_supported_versions(self):
        srv = UpgraderServer()
        res = srv.handle_message(
            _req(1, "initialize", _init_params(
                protocol_version="2",
                supported_protocol_versions=["2", "1"],
            ))
        )
        self.assertEqual(res["result"]["protocol_version"], "1")
        self.assertEqual(res["result"]["extension_info"]["name"], "compozy-upgrader")

    def test_initialize_rejects_bad_params(self):
        for bad in (
            {"protocol_version": "2", "supported_protocol_versions": ["2"]},
            {"session_nonce": "   "},
            {"extension": {"name": "   ", "version": "0.1.0"}},
            {"extension": {"name": "compozy-upgrader", "version": "  "}},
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
            with self.subTest(bad=bad):
                params = _init_params(**bad)
                res = UpgraderServer().handle_message(_req(1, "initialize", params))
                self.assertEqual(res["error"]["code"], -32602)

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

    def test_strict_jsonrpc_envelope_and_nan(self):
        srv = UpgraderServer()
        self.assertEqual(srv.handle_line("{bad")["error"]["code"], -32700)
        self.assertEqual(srv.handle_line('{"jsonrpc":"2.0","id":1,"method":"x","params":NaN}')["error"]["code"], -32700)
        for line in (
            "[]",
            "123",
            '{"id":1,"method":"health_check"}',
            '{"jsonrpc":"2.0","id":1}',
            '{"jsonrpc":"2.0","id":null,"method":"health_check"}',
            '{"jsonrpc":"2.0","id":true,"method":"health_check"}',
            '{"jsonrpc":"2.0","id":1.5,"method":"health_check"}',
            '{"jsonrpc":"2.0","id":"","method":"health_check"}',
            '{"jsonrpc":"2.0","id":1,"method":""}',
        ):
            with self.subTest(line=line):
                res = srv.handle_line(line)
                self.assertEqual(res["error"]["code"], -32600)
        # Response frames are ignored
        self.assertIsNone(srv.handle_line('{"jsonrpc":"2.0","id":1,"result":{}}'))
        self.assertIsNone(srv.handle_line('{"jsonrpc":"2.0","id":1,"error":{"code":-1,"message":"x"}}'))

    def test_rate_limited_poll_returns_typed_rpc_error(self):
        srv = UpgraderServer()
        srv.handle_message(_req(1, "initialize", _init_params()))
        with mock.patch.object(
            server_mod, "poll_releases", side_effect=RateLimitedError("429 rate limit")
        ):
            res = srv.handle_message(
                _req(2, "heartbeat/source_poll", {"kind": "releases"})
            )
        self.assertEqual(res["error"]["code"], CODE_RATE_LIMITED)
        self.assertEqual(res["error"]["data"], {"code": "rate_limited"})

    def test_oversized_line_rejected(self):
        srv = UpgraderServer()
        big = "x" * (MAX_LINE_BYTES + 128) + "\n"
        out = io.StringIO()
        code = srv.serve(io.StringIO(big), out)
        self.assertEqual(code, 0)
        resp = json.loads(out.getvalue().strip())
        self.assertEqual(resp["error"]["code"], -32600)


class TestServerConcurrencyAndSignals(unittest.TestCase):
    def test_health_check_and_cancel_during_slow_poll(self):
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

        srv = UpgraderServer()
        with mock.patch.object(server_mod, "poll_releases", side_effect=slow_poll):
            t = threading.Thread(target=srv.serve, args=(in_stream, out_stream))
            t.start()
            try:
                writer.write(json.dumps(_req(1, "initialize", _init_params())) + "\n")
                writer.flush()
                init_resp = json.loads(out_reader.readline())
                self.assertEqual(init_resp["id"], 1)

                writer.write(json.dumps(_req(2, "heartbeat/source_poll", {"kind": "releases"})) + "\n")
                writer.flush()
                self.assertTrue(started.wait(2.0))

                # health_check responds immediately while poll 2 is blocked
                writer.write(json.dumps(_req(3, "health_check")) + "\n")
                writer.flush()
                hc_resp = json.loads(out_reader.readline())
                self.assertEqual(hc_resp["id"], 3)
                self.assertTrue(hc_resp["result"]["healthy"])

                # $/cancelRequest cancels poll 2 and suppresses its response
                writer.write(json.dumps({
                    "jsonrpc": "2.0", "method": "$/cancelRequest", "params": {"id": 2}
                }) + "\n")
                writer.flush()
                self.assertTrue(cancelled.wait(2.0))

                writer.write(json.dumps(_req(4, "shutdown", {"deadline_ms": 500})) + "\n")
                writer.flush()
                shut_resp = json.loads(out_reader.readline())
                self.assertEqual(shut_resp["id"], 4)
                self.assertTrue(shut_resp["result"]["acknowledged"])
            finally:
                writer.close()
                t.join(timeout=5.0)
                in_stream.close()
                out_stream.close()
                remaining = out_reader.read()
                out_reader.close()
        self.assertEqual(remaining, "")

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
        resps = [json.loads(line) for line in raw_lines]
        self.assertIn("heartbeat_source_kinds", resps[0]["result"])
        self.assertTrue(resps[1]["result"]["healthy"])
        self.assertTrue(resps[2]["result"]["acknowledged"])

    def test_sigterm_exits_cleanly(self):
        proc = subprocess.Popen(
            [sys.executable, "-I", os.path.join(ROOT, "server.py")],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE,
            stderr=subprocess.PIPE, text=True, encoding="utf-8",
        )
        try:
            proc.stdin.write(json.dumps(_req(1, "initialize", _init_params())) + "\n")
            proc.stdin.flush()
            init_line = proc.stdout.readline()
            self.assertEqual(json.loads(init_line)["id"], 1)
            proc.send_signal(signal.SIGTERM)
            rc = proc.wait(timeout=5)
            err = proc.stderr.read()
        finally:
            if proc.poll() is None:
                proc.kill()
            proc.stdin.close()
            proc.stdout.close()
            proc.stderr.close()
        self.assertEqual(rc, 0)
        self.assertEqual(err, "")


if __name__ == "__main__":
    unittest.main()
