import { mkdir, mkdtemp, readdir, readFile, rm, utimes, writeFile } from "node:fs/promises";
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
      const partial = join(
        dirname(bundle.bundle_path),
        "." + bundle.bundle_path.split(/[\\/]/u).at(-1) + ".tmp"
      );
      await writeFile(partial, "partial");
      await utimes(partial, 0, 0);
      const other = join(dirname(partial), ".unrelated.tmp");
      await writeFile(other, "keep");
      await utimes(other, 0, 0);
      await exportDiagnostics({ home, logs, report, now: new Date("2026-08-18T12:00:00Z") });
      await expect(readFile(partial)).rejects.toMatchObject({ code: "ENOENT" });
      expect(await readFile(other, "utf8")).toBe("keep");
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

  /** Exports the given log files of the run "boot-now", which follows the crash of "boot-crashed". */
  async function exportedLogs(files: (home: string) => Record<string, readonly object[]>) {
    const home = await mkdtemp(join(tmpdir(), "compozy-diagnostics-logs-"));
    const logs = join(home, "logs");
    const extracted = join(home, "extracted");
    await mkdir(logs);
    await mkdir(extracted);
    try {
      for (const [name, records] of Object.entries(files(home))) {
        await writeFile(
          join(logs, name),
          records.map(record => `${JSON.stringify(record)}\n`).join("")
        );
      }
      const { bundle_path: file } = await exportDiagnostics({
        home,
        logs,
        report: {
          schema_version: 1,
          boot_id: "boot-now",
          boot_phase: "error",
          app_version: "1.0.0",
          runtime_version: null,
          runtime_owned: null,
          current_error: null,
          previous_crash: {
            boot_id: "boot-crashed",
            boot_phase: "product",
            started_at: "2026-08-16T11:00:00Z",
          },
        },
      });
      await extract({ file, cwd: extracted });
      const read = async (name: string) => await readFile(join(extracted, name), "utf8");
      return {
        desktop: await read("desktop.log"),
        bootstrap: await read("desktop-bootstrap.jsonl"),
      };
    } finally {
      await rm(home, { recursive: true, force: true });
    }
  }
  const line = (boot: string, message: string, fields: object = {}) => ({
    timestamp: "2026-08-16T12:00:00.000Z",
    level: "ERROR",
    boot_id: boot,
    message,
    ...fields,
  });
  const parse = (log: string) =>
    log
      .trimEnd()
      .split("\n")
      .map(text => JSON.parse(text) as Record<string, unknown>);

  // Invariant: the bundle names the cause of a failure and has the run that crashed before it.
  it("Should export the cause of each failure of this run and of the run that crashed", async () => {
    const { desktop, bootstrap } = await exportedLogs(home => ({
      "desktop.log.1": [line("boot-other", "An older run"), line("boot-crashed", "The crash")],
      "desktop.log": [
        line("boot-now", "bootstrap runtime", { error: `open ${join(home, "data")}: denied` }),
        line("boot-now", "read the account", { error: "token=raw-secret", step: 7 }),
      ],
      "desktop-bootstrap.jsonl": [
        line("boot-now", "The start failed", { phase: "start", status: "failed" }),
      ],
    }));
    const exported = { timestamp: "2026-08-16T12:00:00.000Z", level: "error" };
    expect(parse(desktop)).toEqual([
      { ...exported, boot_id: "boot-crashed", message: "The crash" },
      {
        ...exported,
        boot_id: "boot-now",
        message: "bootstrap runtime",
        error: `open ${join("[redacted]", "data")}: denied`,
      },
      {
        ...exported,
        boot_id: "boot-now",
        message: "read the account",
        error: "[redacted]",
      },
    ]);
    expect(parse(bootstrap)).toEqual([
      {
        ...exported,
        boot_id: "boot-now",
        message: "The start failed",
        phase: "start",
        status: "failed",
      },
    ]);
  });

  // Invariant: `compozy app diagnose --bundle` accepts each archive: 16 KiB for a log, 48 KiB in all.
  it("Should keep the newest complete lines of a long run inside the limits of the CLI", async () => {
    const run = Array.from({ length: 400 }, (_, index) =>
      line("boot-now", `Upgrading CompozyOS data, step ${index}`, { phase: "provision" })
    );
    const logs = await exportedLogs(() => ({
      "desktop.log": run,
      "desktop-bootstrap.jsonl.1": run.slice(0, 390),
      "desktop-bootstrap.jsonl": run.slice(390),
    }));
    for (const log of [logs.desktop, logs.bootstrap]) {
      const bytes = Buffer.byteLength(log);
      expect(bytes).toBeLessThanOrEqual(16 * 1024);
      expect(bytes).toBeGreaterThan(15 * 1024);
      const messages = parse(log).map(record => record.message);
      expect(messages).toEqual(run.slice(-messages.length).map(record => record.message));
    }
  });
});
