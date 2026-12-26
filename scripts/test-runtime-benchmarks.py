"""Exercise production-path routing before GitHub Actions schedules costly jobs."""

from pathlib import Path
import runpy
import unittest

checker = runpy.run_path(str(Path(__file__).with_name("check-runtime-benchmarks.py")))
select = checker["select_workloads"]


class WorkloadSelection(unittest.TestCase):
    def test_production_packages(self):
        for package in checker["PACKAGES"]:
            with self.subTest(package=package):
                packages, search, web = select({f"internal/{package}/production.go"}, False)
                self.assertIn(package, packages)
                self.assertFalse(search or web)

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
