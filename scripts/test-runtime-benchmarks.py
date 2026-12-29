"""Exercise production-path routing before GitHub Actions schedules costly jobs."""

from pathlib import Path
import runpy
import unittest

checker = runpy.run_path(str(Path(__file__).with_name("check-runtime-benchmarks.py")))
select = checker["select_workloads"]


class WorkloadSelection(unittest.TestCase):
    def test_production_packages(self):
        for package in checker["PACKAGES"] - {"daemon"}:
            with self.subTest(package=package):
                packages, search, web = select({f"internal/{package}/production.go"}, False)
                self.assertIn(package, packages)
                self.assertFalse(search or web)

    def test_acp_and_consumers(self):
        self.assertEqual(select({"internal/acp/connection_io.go"}, False),
                         ({"acp", "session", "store/sessiondb"}, False, False))

    def test_daemon_entry_points(self):
        for path in (
            "internal/daemon/provider_usage_resolver.go",
            "internal/daemon/hooks_bridge.go",
            "internal/daemon/runtime_perf_bench_test.go",
            "internal/daemon/provider_usage_perf_bench_test.go",
            "internal/api/core/conversions_session_events.go",
            "sdk/go/transport.go",
        ):
            with self.subTest(path=path):
                self.assertEqual(select({path}, False), ({"daemon"}, False, False))
        self.assertEqual(select({"internal/session/catalog_facets.go"}, False),
                         ({"session", "daemon"}, False, False))

    def test_unrelated_daemon_and_config_changes(self):
        self.assertEqual(select({"internal/daemon/telemetry.go", "internal/config/defaults.go"}, False),
                         (set(), False, False))

    def test_transcript_selects_only_codec_and_consumers(self):
        self.assertEqual(select({"internal/transcript/agent_event_codec.go"}, False),
                         ({"transcript", "session", "store/sessiondb"}, False, False))

    def test_workflow_change(self):
        self.assertEqual(select({".github/workflows/runtime-benchmarks.yml"}, False),
                         (checker["PACKAGES"], True, True))

    def test_cross_package_and_mixed_changes(self):
        self.assertEqual(select({
            "internal/workspacefiles/index.go",
            "internal/sessionsearch/search.go",
            "web/src/systems/session/lib/session-thread-repository.ts",
        }, False), ({"workspacefiles", "projectfiles"}, True, True))

    def test_web_only(self):
        self.assertEqual(select({"packages/client-core/src/transcript.ts"}, False), (set(), False, True))

    def test_unrelated_tests(self):
        self.assertEqual(select({"internal/daemon/example_test.go"}, False), (set(), False, False))

    def test_daily_history(self):
        self.assertEqual(select(set(), True), (checker["PACKAGES"], True, True))


if __name__ == "__main__":
    unittest.main()
