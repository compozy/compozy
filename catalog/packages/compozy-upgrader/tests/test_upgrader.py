"""Unit tests for release_check, process_io, and package manifests."""

import json
import os
import re
import subprocess
import sys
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
         rec="", last_error=""):
    return {"runtime": {"status": status, "current_version": cur,
                        "latest_version": lat, "install_method": method,
                        "managed": managed, "release_url": url,
                        "recommendation": rec, "last_error": last_error}}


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


def _fail_http(url, headers=None, timeout=10):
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
    def test_normalize_version(self):
        cases = {"  v0.8.2  ": "0.8.2", "V1.0.0": "1.0.0",
                 "0.9.0": "0.9.0", "": "", "v": ""}
        for raw, want in cases.items():
            self.assertEqual(normalize_version(raw), want)

    def test_sanitize_item_key_prefixes_without_collision(self):
        self.assertRegex(sanitize_item_key("compozy-release:0.8.2..0.9.0"), KEY_RE)
        self.assertRegex(sanitize_item_key(" bad key!*x "), KEY_RE)
        self.assertRegex(sanitize_item_key(""), KEY_RE)
        self.assertNotEqual(sanitize_item_key(".1"), sanitize_item_key("_1"))
        self.assertLessEqual(len(sanitize_item_key("a" * 500)), 200)

    def test_bound_utf8(self):
        self.assertEqual(bound_utf8("hello", 3), "hel")
        cut = bound_utf8("héllo 🌍 world", 10)
        self.assertLessEqual(len(cut.encode("utf-8")), 10)
        cut.encode("utf-8").decode("utf-8")
        self.assertEqual(bound_utf8("x", 0), "")

    def test_resolve_compozy_bin_strips_whitespace(self):
        with mock.patch.dict(os.environ, {"COMPOZY_BIN": "  /tmp/fake-compozy  "}):
            self.assertEqual(resolve_compozy_bin(), "/tmp/fake-compozy")
        with mock.patch.dict(os.environ, {}, clear=False):
            os.environ.pop("COMPOZY_BIN", None)
            with mock.patch("shutil.which", return_value="/usr/bin/compozy"):
                self.assertEqual(resolve_compozy_bin(), "/usr/bin/compozy")

    def test_https_url_validation(self):
        self.assertTrue(is_valid_https_url("https://github.com/compozy/compozy"))
        self.assertFalse(is_valid_https_url("http://github.com/compozy/compozy"))
        self.assertFalse(is_valid_https_url("https:// "))
        self.assertFalse(is_valid_https_url("https://example.com/a\nb"))
        self.assertFalse(is_valid_https_url("https://example.com/a\x00b"))
        self.assertFalse(is_valid_https_url("https://example.com/" + "a" * 2040))

    def test_trim_attributes_always_under_limit(self):
        huge = {
            "kind": "compozy_release",
            "current_version": "1." * 1500,
            "latest_version": "2." * 1500,
            "install_method": "m" * 1000,
            "managed": False,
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
    def _poll(self, req_update, req_status=None, http_get=None, request=None):
        req = {"params": {}, "state": {}, "limits": {}}
        req.update(request or {})
        return poll_releases(req, runner=_runner(req_update, status=req_status),
                             http_get=http_get or _fail_http)

    def test_up_to_date_and_dry_run_state(self):
        res = self._poll(_upd(status="up-to-date", lat="0.8.2"))
        self.assertEqual(res, {"items": [], "state": {"last_seen_version": "0.8.2"}})
        dry = self._poll(_upd(status="up-to-date", lat="0.8.2"),
                         request={"dry_run": True, "state": {"notified_key": "k"}})
        self.assertEqual(dry, {"items": []})
        self.assertNotIn("state", dry)

    def test_transient_statuses_preserve_cursor(self):
        for status in ("applying", "blocked", "staged", "unsupported"):
            with self.subTest(status=status):
                res = self._poll(_upd(status=status),
                                 request={"state": {"notified_key": "old"}})
                self.assertEqual(res, {"items": []})
                self.assertNotIn("state", res)

    def test_same_version_after_v_prefix_is_up_to_date(self):
        res = self._poll(_upd(cur="v0.8.2", lat="0.8.2"))
        self.assertEqual(res["items"], [])

    def test_available_item_bounds_and_limits(self):
        res = self._poll(_upd(), _st(),
                         http_get=lambda u, headers=None, timeout=10: dict(_meta()),
                         request={"limits": {"max_summary_bytes": 120}})
        self.assertEqual(len(res["items"]), 1)
        item = res["items"][0]
        self.assertRegex(item["key"], KEY_RE)
        self.assertLessEqual(len(item["summary"].encode("utf-8")), 120)
        wire = json.dumps(item["attributes"], separators=(",", ":")).encode("utf-8")
        self.assertLessEqual(len(wire), MAX_ATTRIBUTES_BYTES)
        self.assertEqual(res["state"]["notified_key"], item["key"])
        self.assertEqual(res["state"]["last_seen_version"], "0.9.0")

    def test_max_items_zero_and_tiny_max_state_bytes(self):
        zero = self._poll(_upd(), _st(), request={"limits": {"max_items": 0}})
        self.assertEqual(zero, {"items": []})
        tiny = self._poll(_upd(), _st(), request={"limits": {"max_state_bytes": 10}})
        self.assertEqual(len(tiny["items"]), 1)
        self.assertNotIn("state", tiny)

    def test_dedup_and_dry_run_omit_state(self):
        first = self._poll(_upd(), _st())
        again = poll_releases(
            {"params": {}, "state": first["state"]},
            runner=_runner(_upd(), status=_st()), http_get=_fail_http)
        self.assertEqual(again, {"items": []})
        dry = self._poll(_upd(), _st(),
                         request={"dry_run": True, "state": first["state"]})
        self.assertEqual(len(dry["items"]), 1)
        self.assertNotIn("state", dry)

    def test_force_and_newer_version_reemit(self):
        key = sanitize_item_key("compozy-release:0.8.2..0.9.0")
        forced = self._poll(_upd(), _st(),
                            request={"params": {"force": True},
                                     "state": {"notified_key": key}})
        self.assertEqual(len(forced["items"]), 1)
        newer = self._poll(_upd(lat="0.10.0"), _st(),
                           request={"state": {"notified_key": key}})
        self.assertNotEqual(newer["items"][0]["key"], key)

    def test_long_current_version_keeps_latest_in_key(self):
        res = self._poll(_upd(cur="1." + "0" * 180, lat="0.9.0"), _st())
        self.assertIn("0.9.0", res["items"][0]["key"])

    def test_idle_matrix_fail_closed(self):
        cases = [
            (_st(), True),
            (_st(badges={"idle": 3, "done": 2, "stopped": 1, "failed": 1}), True),
            (_st(badges={"running": 1}), False),
            (_st(badges={"waiting-for-auth": 1}), False),
            (_st(badges={"needs-attention": 1}), False),
            (_st(badges={"hung": 1}), False),
            (_st(badges={"unhealthy": 1}), False),
            (_st(badges={"future-unknown-badge": 1}), False),
            (_st(statuses={"stopping": 1}), False),
            (_st(queued=2), False),
            (_st(runs=[{"status": "running", "count": 1}]), False),
            (_st(runs=[{"status": "completed", "count": 12},
                       {"status": "failed", "count": 3}]), True),
            (_st(orphans=1), False),
            (_st(stuck=[{"id": "run-1"}]), False),
            (_st(daemon="stopped"), False),
        ]
        for payload, want_idle in cases:
            with self.subTest(payload=payload):
                res = self._poll(_upd(), payload)
                self.assertEqual(res["items"][0]["attributes"]["daemon_idle"],
                                 want_idle)

    def test_check_update_error_paths_and_rate_limit(self):
        with self.assertRaises(RateLimitedError):
            self._poll(_upd(status="failed", last_error="GitHub API rate limit exceeded"))
        with self.assertRaises(RateLimitedError):
            check_update(runner=_runner(update_code=1, update_err="HTTP 429 rate_limit"))
        with self.assertRaises(RuntimeError):
            check_update(runner=_runner(update_code=1, update_err="boom"))
        with self.assertRaises(RuntimeError):
            check_update(runner=_runner(update="{bad json"))
        def slow(cmd, timeout=None):
            raise subprocess.TimeoutExpired(cmd, timeout)
        with self.assertRaises(RuntimeError):
            check_update(runner=slow)

    def test_falsy_non_dict_params_rejected(self):
        for bad in ([], "", 0, False):
            with self.subTest(bad=bad):
                with self.assertRaises(ValueError):
                    poll_releases({"params": bad}, runner=_runner(_upd()))

    def test_status_failure_fails_closed(self):
        runner = _runner(_upd(), status=_st(), status_code=1)
        res = poll_releases({"params": {}}, runner=runner, http_get=_fail_http)
        attrs = res["items"][0]["attributes"]
        self.assertFalse(attrs["daemon_idle"])
        self.assertEqual((attrs["busy_sessions"], attrs["queued_tasks"],
                          attrs["active_task_runs"]), (-1, -1, -1))

    def test_managed_and_invalid_url(self):
        res = self._poll(_upd(managed=True, rec="brew upgrade compozy",
                              url="https://example.com/\nfoo"), _st())
        self.assertIn("brew upgrade compozy", res["items"][0]["summary"])
        self.assertNotIn("url", res["items"][0])


class TestFetchMetadataAndRedirects(unittest.TestCase):
    def test_empty_tag_and_v_prefix(self):
        seen = []
        self.assertEqual(fetch_release_metadata("", http_get=_fail_http),
                         {"published_at": "", "title": ""})
        got = fetch_release_metadata(
            "0.9.0",
            http_get=lambda u, headers=None, timeout=10: (seen.append(u) or dict(_meta())),
        )
        self.assertTrue(seen[0].endswith("/releases/tags/v0.9.0"))
        self.assertEqual(got["title"], "CompozyOS 0.9.0")

    def test_oversized_responses_degrade(self):
        big_bytes = b"{" + b" " * (MAX_GITHUB_RESPONSE_BYTES + 10) + b"}"
        self.assertEqual(
            fetch_release_metadata("v0.9.0", http_get=lambda *a, **kw: big_bytes),
            {"published_at": "", "title": ""},
        )
        self.assertEqual(
            fetch_release_metadata("v0.9.0", http_get=lambda *a, **kw: big_bytes.decode()),
            {"published_at": "", "title": ""},
        )

    def test_redirect_handler_strips_auth_and_blocks_http(self):
        handler = SafeGitHubRedirectHandler()
        req = urllib.request.Request(
            "https://api.github.com/repos/compozy/compozy/releases/tags/v0.9.0",
            headers={"Authorization": "Bearer secret-token"},
        )
        cross = handler.redirect_request(
            req, None, 302, "Found", {}, "https://evil.example/release"
        )
        self.assertFalse(cross.has_header("Authorization"))
        same = handler.redirect_request(
            req, None, 302, "Found", {}, "https://api.github.com/repos/other/path"
        )
        self.assertTrue(same.has_header("Authorization"))
        with self.assertRaises(urllib.error.HTTPError):
            handler.redirect_request(
                req, None, 302, "Found", {}, "http://api.github.com/downgrade"
            )


class TestPackage(unittest.TestCase):
    def _read(self, rel):
        with open(os.path.join(ROOT, rel), encoding="utf-8") as fh:
            return fh.read()

    def test_extension_toml_manifest(self):
        text = self._read("extension.toml")
        if tomllib is not None:
            data = tomllib.loads(text)
            self.assertEqual(data["extension"]["name"], "compozy-upgrader")
            self.assertEqual(data["extension"]["version"], "0.1.1")
            self.assertEqual(data["extension"]["min_compozy_version"], "0.8.2")
            self.assertEqual(data["capabilities"]["provides"], ["heartbeat.source"])
            self.assertEqual(data["subprocess"]["command"], "python3")
            self.assertEqual(data["resources"]["agents"][0]["path"], "agents")
        else:
            self.assertIn('name = "compozy-upgrader"', text)
            self.assertIn('"heartbeat.source"', text)

    def test_agent_and_heartbeat_frontmatter(self):
        agent_text = self._read("agents/compozy-upgrader/AGENT.md")
        agent_fm = _parse_frontmatter(agent_text)
        self.assertEqual(agent_fm["name"], "compozy-upgrader")
        self.assertEqual(agent_fm["kind"], "always_on")
        for banned in ("provider", "model", "reasoning_effort",
                       "session_approval", "permission_rules", "workspace_access"):
            self.assertNotIn(banned, agent_fm)
        self.assertIn("compozy undrain -o json", agent_text)
        self.assertIn("daemon_restarted: false", agent_text)
        self.assertIn("compozy account status -o json", agent_text)

        hb_text = self._read("agents/compozy-upgrader/HEARTBEAT.md")
        hb_fm = _parse_frontmatter(hb_text)
        self.assertEqual(hb_fm["version"], "1")
        self.assertEqual(hb_fm["enabled"], "true")
        self.assertIn("kind: compozy-upgrader/releases", hb_text)
        self.assertIn("NOTHING_TO_REPORT", hb_text)
        self.assertIn("item_keys", hb_text)


if __name__ == "__main__":
    unittest.main()
