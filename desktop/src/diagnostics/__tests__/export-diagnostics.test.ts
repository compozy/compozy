import { mkdir, mkdtemp, readdir, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";

import { extract } from "tar";
import { describe, expect, it } from "vitest";

import { exportDiagnostics } from "../export-diagnostics";

// Invariant: diagnostics remain exportable from shell-owned state when no runtime binary exists.
describe("desktop diagnostic exporter", () => {
  it("Should create a redacted local archive without executing the runtime", async () => {
    const home = await mkdtemp(join(tmpdir(), "compozy-diagnostics-"));
    const logs = join(home, "logs");
    const extracted = join(home, "extracted");
    await mkdir(logs, { recursive: true });
    await mkdir(extracted);
    const report = {
      schema_version: 1 as const,
      boot_id: "boot-1",
      boot_phase: "error",
      app_version: "1.0.0",
      runtime_version: null,
      runtime_owned: null,
      current_error: { code: "bundle_invalid", safe_message: "Runtime bundle is invalid." },
      previous_crash: null,
    };
    try {
      await writeFile(
        join(logs, "desktop.log"),
        [
          JSON.stringify({
            timestamp: "2026-08-16T12:00:00Z",
            level: "ERROR",
            boot_id: "boot-1",
            message: "Bundle verification failed",
          }),
          JSON.stringify({
            timestamp: "2026-08-16T12:00:01Z",
            level: "ERROR",
            boot_id: "boot-1",
            message: "token=raw-secret",
          }),
        ].join("\n"),
        "utf8"
      );
      const bundle = await exportDiagnostics({
        home,
        logs,
        report,
        now: new Date("2026-08-16T12:00:00Z"),
      });
      expect(bundle.bytes).toBeGreaterThan(0);
      expect(dirname(bundle.bundle_path)).toBe(join(home, "support-bundles"));
      await extract({ file: bundle.bundle_path, cwd: extracted });
      expect(JSON.parse(await readFile(join(extracted, "manifest.json"), "utf8"))).toMatchObject({
        schema_version: 1,
        kind: "compozyos_desktop_diagnostics",
        report: { boot_id: "boot-1" },
      });
      const desktopLog = await readFile(join(extracted, "desktop.log"), "utf8");
      expect(desktopLog).toContain("Bundle verification failed");
      expect(desktopLog).not.toContain("raw-secret");
    } finally {
      await rm(home, { recursive: true, force: true });
    }
  });

  it("Should exclude backups/ and upgrade/ directories from exported diagnostic bundles", async () => {
    const home = await mkdtemp(join(tmpdir(), "compozy-diagnostics-upgrade-"));
    const logs = join(home, "logs");
    const backups = join(home, "backups");
    const upgrade = join(home, "upgrade");
    const extracted = join(home, "extracted");
    await mkdir(logs, { recursive: true });
    await mkdir(backups, { recursive: true });
    await mkdir(upgrade, { recursive: true });
    await mkdir(extracted);
    try {
      await writeFile(
        join(backups, "compozy-00236-20261208T000000Z.db"),
        "raw-claim-token-secret",
        "utf8"
      );
      await writeFile(join(backups, "compozy-00236-20261208T000000Z.db.ok"), "committed\n", "utf8");
      await writeFile(join(upgrade, "compozy.db"), "staging-vault-secret", "utf8");
      await writeFile(
        join(upgrade, "status.json"),
        '{"state":"failed","code":"database_upgrade_failed","step":"step_4_convert"}\n',
        "utf8"
      );
      const bundle = await exportDiagnostics({
        home,
        logs,
        report: {
          schema_version: 1,
          boot_id: "boot-upgrade",
          boot_phase: "error",
          app_version: "0.9.0",
          runtime_version: null,
          runtime_owned: null,
          current_error: {
            code: "database_upgrade_failed",
            safe_message: "Your data is safe and unchanged.",
            step: "step_4_convert",
          },
          previous_crash: null,
        },
        now: new Date("2026-12-08T12:00:00Z"),
      });
      await extract({ file: bundle.bundle_path, cwd: extracted });
      const files = await readdir(extracted, { recursive: true });
      expect(files).toEqual(["manifest.json"]);
      expect(files.some(name => name.includes("backups") || name.includes("upgrade"))).toBe(false);
    } finally {
      await rm(home, { recursive: true, force: true });
    }
  });
});
