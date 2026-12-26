"""Unit tests for release_check, process_io, and package manifests."""

import json
import os
import re
import subprocess
import sys
import threading
import time
import unittest
import urllib.error
import urllib.request
from types import SimpleNamespace as NS
from unittest import mock

try:
    import tomllib
except ImportError:
    tomllib = None

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, ROOT)

from process_io import (  # noqa: E402
    CancelledError,
    MAX_GITHUB_RESPONSE_BYTES,
    RateLimitedError,
    SafeGitHubRedirectHandler,
    bound_utf8,
    fetch_release_metadata,
    is_valid_https_url,
    normalize_version,
    resolve_compozy_bin,
    sanitize_item_key,
)
from release_check import (  # noqa: E402
    MAX_ATTRIBUTES_BYTES,
    _trim_attributes,
    check_update,
    poll_releases,
)

KEY_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._:/#@+\-]{0,199}$")


def _runner(update=None, update_code=0, update_err="", status=None, status_code=0):
    def run(cmd, timeout=None):
        if "update" in cmd:
            body = update if isinstance(update, str) else json.dumps(update or {})
            return NS(returncode=update_code, stdout=body, stderr=update_err)
        body = status if isinstance(status, str) else json.dumps(status or {})
        return NS(returncode=status_code, stdout=body, stderr="")
    return run


def _upd(cur="0.8.2", lat="v0.9.0", status="available", managed=False,
         method="direct-binary",
         url="https://github.com/compozy/compozy/releases/tag/v0.9.0",
         rec="", last_error="", available=None, supported=None):
    rt = {"status": status, "current_version": cur,
          "latest_version": lat, "install_method": method,
          "managed": managed, "release_url": url,
          "recommendation": rec, "last_error": last_error}
    if available is not None:
        rt["available"] = available
    if supported is not None:
        rt["supported"] = supported
    return {"runtime": rt}


def _st(daemon="running", badges=None, statuses=None, queued=0, runs=None,
        orphans=0, stuck=None):
    tasks = {"queue_depth_total": queued,
             "run_totals": runs if runs is not None else [],
             "active_orphan_runs": orphans}
    if stuck is not None:
        tasks["stuck_runs"] = stuck
    return {"daemon": {"status": daemon},
            "sessions": {"by_badge": badges or {}, "by_status": statuses or {}},
            "tasks": tasks}


def _meta():
    return {"published_at": "2026-01-01T00:00:00Z", "name": "CompozyOS 0.9.0"}


def _fail_http(url, headers=None, timeout=5):
    raise TimeoutError("no network in tests")


def _parse_frontmatter(text: str) -> dict:
    lines = text.splitlines()
    if not lines or lines[0].strip() != "---":
        raise AssertionError("missing opening frontmatter delimiter")
    end = lines.index("---", 1)
    result = {}
    for line in lines[1:end]:
        if ":" in line and not line.startswith(" "):
            key, val = line.split(":", 1)
            result[key.strip()] = val.strip().strip('"')
    return result


class TestHelpers(unittest.TestCase):
    def test_normalize_and_sanitize_and_bound(self):
        self.assertEqual(normalize_version("  v0.8.2  "), "0.8.2")
        self.assertEqual(normalize_version("V1.0.0"), "1.0.0")
        self.assertRegex(sanitize_item_key(" bad key!*x "), KEY_RE)
        self.assertNotEqual(sanitize_item_key(".1"), sanitize_item_key("_1"))
        self.assertLessEqual(len(sanitize_item_key("a" * 500)), 200)
        cut = bound_utf8("héllo 🌍 world", 10)
        self.assertLessEqual(len(cut.encode("utf-8")), 10)
        cut.encode("utf-8").decode("utf-8")

    def test_resolve_compozy_bin_strips_whitespace(self):
        with mock.patch.dict(os.environ, {"COMPOZY_BIN": "  /tmp/fake-compozy  "}):
            self.assertEqual(resolve_compozy_bin(), "/tmp/fake-compozy")

    def test_https_url_validation_handles_malformed_ipv6_and_ports(self):
        self.assertTrue(is_valid_https_url("https://github.com/compozy/compozy"))
        self.assertTrue(is_valid_https_url("https://github.com:443/compozy"))
        for bad in (
            "http://github.com/compozy/compozy",
            "https:// ",
            "https://example.com/a\nb",
            "https://example.com/" + "a" * 2040,
            "https://[::1/bad-bracket",
            "https://example.com:notaport/release",
            "https://example.com:99999/release",
        ):
            with self.subTest(bad=bad):
                self.assertFalse(is_valid_https_url(bad))

    def test_trim_attributes_always_under_limit(self):
        huge = {
            "kind": "compozy_release",
            "current_version": "1." * 1500,
            "latest_version": "2." * 1500,
            "install_method": "m" * 1000,
            "managed": False,
            "self_update_supported": True,
            "recommendation": "r" * 2000,
            "published_at": "p" * 500,
            "daemon_idle": True,
            "busy_sessions": 0,
            "queued_tasks": 0,
            "active_task_runs": 0,
            "release_title": "t" * 2000,
        }
        trimmed = _trim_attributes(huge)
        wire = json.dumps(trimmed, separators=(",", ":")).encode("utf-8")
        self.assertLessEqual(len(wire), MAX_ATTRIBUTES_BYTES)


class TestPollReleases(unittest.TestCase):
    def _poll(self, req_update, req_status=None, http_get=None, request=None, **kw):
        req = {"params": {}, "state": {}, "limits": {}}
        req.update(request or {})
        return poll_releases(req, runner=_runner(req_update, status=req_status),
                             http_get=http_get or _fail_http, **kw)

    def test_up_to_date_and_dry_run_state(self):
        res = self._poll(_upd(status="up-to-date", lat="0.8.2"))
        self.assertEqual(res, {"items": [], "state": {"last_seen_version": "0.8.2"}})
        dry = self._poll(_upd(status="up-to-date", lat="0.8.2"),
                         request={"dry_run": True, "state": {"notified_key": "k"}})
        self.assertEqual(dry, {"items": []})

    def test_windows_unsupported_available_emits_analysis_item(self):
        win = _upd(status="unsupported", available=True, supported=False,
                   managed=False, rec="Download the Windows archive manually.")
        res = self._poll(win, _st())
        self.assertEqual(len(res["items"]), 1)
        item = res["items"][0]
        self.assertFalse(item["attributes"]["self_update_supported"])
        self.assertFalse(item["attributes"]["managed"])
        self.assertIn("Download the Windows archive manually.", item["summary"])
        # Up-to-date or dev unsupported emits nothing
        self.assertEqual(
            self._poll(_upd(status="unsupported", available=False, supported=False,
                            cur="0.8.2", lat="0.8.2"))["items"],
            [],
        )
        dev = self._poll(_upd(status="unsupported", available=False, supported=False,
                              cur="dev", lat="v0.9.0"),
                         request={"state": {"notified_key": "keep"}})
        self.assertEqual(dev, {"items": []})

    def test_transient_statuses_preserve_cursor(self):
        for status in ("applying", "blocked", "staged", "canceled"):
            with self.subTest(status=status):
                res = self._poll(_upd(status=status),
                                 request={"state": {"notified_key": "old"}})
                self.assertEqual(res, {"items": []})

    def test_shared_poll_deadline_skips_metadata_when_budget_low(self):
        meta_called = []
        def slow_update_runner(cmd, timeout=None):
            if "update" in cmd:
                time.sleep(0.15)
                return NS(returncode=0, stdout=json.dumps(_upd()), stderr="")
            return NS(returncode=0, stdout=json.dumps(_st()), stderr="")
        res = poll_releases(
            {"params": {}},
            runner=slow_update_runner,
            http_get=lambda *a, **kw: meta_called.append(1) or _meta(),
            poll_budget=1.2,
        )
        self.assertEqual(len(res["items"]), 1)
        self.assertEqual(meta_called, [])

    def test_dedup_preserves_full_version_pair_beyond_80_bytes(self):
        prefix = "1." + "0" * 85
        r1 = self._poll(_upd(cur="0.8.2", lat=prefix + "-rc1"), _st())
        r2 = self._poll(_upd(cur="0.8.2", lat=prefix + "-rc2"), _st(),
                        request={"state": r1["state"]})
        self.assertEqual(len(r2["items"]), 1)
        self.assertNotEqual(r1["items"][0]["key"], r2["items"][0]["key"])
        self.assertRegex(r1["items"][0]["key"], KEY_RE)
        self.assertRegex(r2["items"][0]["key"], KEY_RE)
        # Same pair deduplicates cleanly
        r1_dup = self._poll(_upd(cur="0.8.2", lat=prefix + "-rc1"), _st(),
                            request={"state": r1["state"]})
        self.assertEqual(r1_dup, {"items": []})

    def test_idle_matrix_and_invalid_counters_fail_closed(self):
        loops = {"queue_depth_total": 0, "active_executions": 0, "active_orphan_executions": 0}
        cases = [
            (dict(_st(queued=1), loop_executions=loops), True),
            (dict(_st(), loop_executions=dict(loops, active_executions=2)), False),
            (dict(_st(), loop_executions=dict(loops, active_orphan_executions=1)), False),
            (dict(_st(), loop_executions=dict(loops, queue_depth_total=1)), False),
            (dict(_st(), loop_executions=dict(loops, stuck_executions=[{}])), False),
            (dict(_st(), loop_executions=dict(loops, active_executions=True)), False),
            (dict(_st(), loop_executions={}), False),
            (dict(_st(), loop_executions=None), False),
            ({"daemon": {"status": "running"}, "sessions": {}}, False),
            (_st(), True),
            (_st(badges={"idle": 3, "done": 2, "stopped": 1, "failed": 1}), True),
            (_st(badges={"waiting-for-auth": 1}), False),
            (_st(badges={"needs-attention": 1}), False),
            (_st(badges={"future-unknown-badge": 1}), False),
            (_st(badges={"idle": "bad"}), False),
            (_st(statuses={"stopping": 1}), False),
            (_st(queued=2), False),
            (_st(queued="unknown"), False),
            (_st(queued=True), False),
            (_st(queued=-1), False),
            (_st(runs=[{"status": "running", "count": 1}]), False),
            (_st(runs=[{"count": 1}]), False),
            (_st(runs=[{"status": "", "count": 1}]), False),
            (_st(runs={"": 1}), False),
            (_st(runs=[{"status": "completed", "count": "bad"}]), False),
            (_st(runs=[{"status": "completed", "count": 12}]), True),
            (_st(orphans=1), False),
            (_st(orphans="bad"), False),
            (_st(stuck=[{"id": "run-1"}]), False),
            (_st(daemon="stopped"), False),
            ({"daemon": {"status": "running"}, "sessions": [], "tasks": {}}, False),
            ({"daemon": {"status": "running"}, "sessions": False, "tasks": {}}, False),
            ({"daemon": {"status": "running"}, "sessions": "", "tasks": {}}, False),
            ({"daemon": {"status": "running"}, "sessions": {}, "tasks": []}, False),
            ({"daemon": {"status": "running"}, "sessions": {}, "tasks": 0}, False),
            ({"daemon": [], "sessions": {}, "tasks": {}}, False),
        ]
        for payload, want_idle in cases:
            with self.subTest(payload=payload):
                res = self._poll(_upd(), payload)
                self.assertEqual(res["items"][0]["attributes"]["daemon_idle"],
                                 want_idle)

    def test_active_execution_diagnostics_do_not_inflate_the_count(self):
        loops = {"queue_depth_total": 0, "active_executions": 1,
                 "active_orphan_executions": 1, "stuck_executions": [{"execution_id": "one"}]}
        for counters, count in ((loops, 1), (dict(loops, active_executions=0), -1)):
            with self.subTest(counters=counters):
                result = self._poll(_upd(), dict(_st(), loop_executions=counters))
                attrs = result["items"][0]["attributes"]
                self.assertFalse(attrs["daemon_idle"])
                self.assertEqual(attrs["active_task_runs"], count)

    def test_check_update_failure_paths_and_status_failure(self):
        with self.assertRaises(RuntimeError):
            check_update(runner=_runner(update_code=1, update_err="network down"))
        with self.assertRaises(RuntimeError):
            check_update(runner=_runner(update="{bad json"))
        with self.assertRaises(RuntimeError):
            check_update(runner=_runner(update="[]"))
        def slow_timeout(cmd, timeout=None):
            raise subprocess.TimeoutExpired(cmd, timeout)
        with self.assertRaises(RuntimeError):
            check_update(runner=slow_timeout)
        res = poll_releases(
            {"params": {}},
            runner=_runner(_upd(), status=_st(), status_code=1),
            http_get=_fail_http,
        )
        attrs = res["items"][0]["attributes"]
        self.assertFalse(attrs["daemon_idle"])
        self.assertEqual(
            (attrs["busy_sessions"], attrs["queued_tasks"], attrs["active_task_runs"]),
            (-1, -1, -1),
        )

    def test_force_newer_managed_and_fetch_disabled(self):
        key = sanitize_item_key("compozy-release:0.8.2..0.9.0")
        forced = self._poll(_upd(), _st(),
                            request={"params": {"force": True},
                                     "state": {"notified_key": key}})
        self.assertEqual(len(forced["items"]), 1)
        newer = self._poll(_upd(lat="0.10.0"), _st(),
                           request={"state": {"notified_key": key}})
        self.assertNotEqual(newer["items"][0]["key"], key)
        managed = self._poll(_upd(managed=True, rec="brew upgrade compozy"), _st())
        self.assertIn("brew upgrade compozy", managed["items"][0]["summary"])
        self.assertTrue(managed["items"][0]["attributes"]["managed"])
        self.assertFalse(managed["items"][0]["attributes"]["self_update_supported"])
        def boom(*a, **kw):
            raise AssertionError("http should not be called")
        no_http = self._poll(_upd(), _st(), http_get=boom,
                             request={"params": {"fetch_github_release": False}})
        self.assertEqual(len(no_http["items"]), 1)

    def test_rate_limit_classified_before_500_byte_truncation(self):
        long_err = ("x" * 600) + " HTTP 429 rate limit exceeded"
        with self.assertRaises(RateLimitedError):
            self._poll(_upd(status="failed", last_error=long_err))
        with self.assertRaises(RateLimitedError):
            check_update(runner=_runner(update_code=1, update_err=long_err))

    def test_malformed_url_does_not_fail_poll_and_limits_apply(self):
        res = self._poll(_upd(url="https://[::1/bad"), _st(),
                         request={"limits": {"max_summary_bytes": 120}})
        self.assertEqual(len(res["items"]), 1)
        self.assertNotIn("url", res["items"][0])
        self.assertLessEqual(len(res["items"][0]["summary"].encode("utf-8")), 120)
        self.assertEqual(self._poll(_upd(), _st(), request={"limits": {"max_items": 0}}),
                         {"items": []})
        for bad in ([], "", 0, False):
            with self.assertRaises(ValueError):
                poll_releases({"params": bad}, runner=_runner(_upd()))


class TestFetchMetadataAndRedirects(unittest.TestCase):
    def test_size_limit_boundary_distinguishes_rejection_from_parsing(self):
        prefix = '{"name":"CompozyOS 0.9.0","published_at":"2026-01-01T00:00:00Z"'
        suffix = "}"
        pad_ok = MAX_GITHUB_RESPONSE_BYTES - len(prefix) - len(suffix)
        below_str = prefix + (" " * pad_ok) + suffix
        above_str = prefix + (" " * (pad_ok + 1)) + suffix
        self.assertEqual(len(below_str.encode("utf-8")), MAX_GITHUB_RESPONSE_BYTES)
        self.assertEqual(len(above_str.encode("utf-8")), MAX_GITHUB_RESPONSE_BYTES + 1)
        for payload, want_title in (
            (below_str, "CompozyOS 0.9.0"),
            (above_str, ""),
            (below_str.encode("utf-8"), "CompozyOS 0.9.0"),
            (above_str.encode("utf-8"), ""),
        ):
            got = fetch_release_metadata("v0.9.0", http_get=lambda *a, **kw: payload)
            self.assertEqual(got["title"], want_title)

    def test_redirect_handler_avoids_reading_body_and_strips_auth(self):
        handler = SafeGitHubRedirectHandler()
        req = urllib.request.Request(
            "https://api.github.com/repos/compozy/compozy/releases/tags/v0.9.0",
            headers={"Authorization": "Bearer secret-token"},
        )
        cross = handler.redirect_request(
            req, None, 302, "Found", {}, "https://evil.example/release"
        )
        self.assertFalse(cross.has_header("Authorization"))
        with self.assertRaises(urllib.error.HTTPError):
            handler.redirect_request(
                req, None, 302, "Found", {}, "http://api.github.com/downgrade"
            )
        # Verify http_error_302 closes fp without calling fp.read()
        closed = []
        class NoReadFP:
            def read(self, *a, **kw):
                raise AssertionError("redirect handler must not read redirect body")
            def close(self):
                closed.append(True)
        opened = []
        handler.parent = NS(open=lambda r, timeout=None: opened.append(r) or "ok")
        res = handler.http_error_302(
            req, NoReadFP(), 302, "Found", {"location": "https://api.github.com/next"}
        )
        self.assertEqual(res, "ok")
        self.assertEqual(closed, [True])
        self.assertEqual(len(opened), 1)

    def test_fetch_metadata_respects_cancel_event_and_deadline(self):
        ev = threading.Event()
        ev.set()
        with self.assertRaises(CancelledError):
            fetch_release_metadata("v0.9.0", cancel_event=ev)

        blocker = threading.Event()
        class SlowOpener:
            def open(self, req, timeout=None):
                blocker.wait(timeout=2.0)
                return NS(read=lambda n=-1: b"{}", close=lambda: None,
                          __enter__=lambda s: s, __exit__=lambda s, *a: False)

        with mock.patch("urllib.request.build_opener", return_value=SlowOpener()):
            t0 = time.monotonic()
            got = fetch_release_metadata("v0.9.0", timeout=0.12)
            self.assertEqual(got, {"published_at": "", "title": ""})
            self.assertLess(time.monotonic() - t0, 0.5)
        blocker.set()


class TestPackage(unittest.TestCase):
    def _read(self, rel):
        with open(os.path.join(ROOT, rel), encoding="utf-8") as fh:
            return fh.read()

    def test_extension_toml_and_agent_manifests(self):
        text = self._read("extension.toml")
        if tomllib is not None:
            data = tomllib.loads(text)
            self.assertEqual(data["extension"]["name"], "compozy-upgrader")
            self.assertEqual(data["extension"]["version"], "0.1.4")
            self.assertEqual(data["extension"]["min_compozy_version"], "0.8.2")
            self.assertEqual(data["capabilities"]["provides"], ["heartbeat.source"])
            self.assertEqual(data["resources"]["agents"][0]["path"], "agents")
        agent_text = self._read("agents/compozy-upgrader/AGENT.md")
        agent_fm = _parse_frontmatter(agent_text)
        self.assertEqual(agent_fm["name"], "compozy-upgrader")
        self.assertEqual(agent_fm["display_name"], "CompozyOS Upgrader")
        self.assertIn("self_update_supported", agent_text)
        hb_text = self._read("agents/compozy-upgrader/HEARTBEAT.md")
        hb_fm = _parse_frontmatter(hb_text)
        self.assertEqual(hb_fm["version"], "1")
        self.assertIn("self_update_supported", hb_text)
        self.assertIn("NOTHING_TO_REPORT", hb_text)


if __name__ == "__main__":
    unittest.main()
