import { spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { appendFile, chmod, mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { describe, expect, it, vi } from "vitest";

import type { BootstrapEvent } from "../bootstrap-event";
import { BootstrapRunner } from "../bootstrap-runner";

// Real processes still run. The spy only records when the runner starts them.
vi.mock("node:child_process", async importOriginal => {
  const original = await importOriginal<typeof import("node:child_process")>();
  return { ...original, spawn: vi.fn(original.spawn) };
});

// Invariant: every bootstrap event the runtime emits is persisted to desktop-bootstrap.jsonl with
// its diagnostic fields. Owner: desktop bootstrap runner. Canonical suite: bootstrap-runner.test.ts.
describe("BootstrapRunner", () => {
  it.skipIf(process.platform === "win32")(
    "Should persist data-migration progress emitted by the runtime",
    async () => {
      const directory = await mkdtemp(join(tmpdir(), "compozy-desktop-bootstrap-runner-"));
      const bundle = join(directory, "compozy");
      const manifest = join(directory, "runtime-manifest.json");
      const logPath = join(directory, "logs", "desktop-bootstrap.jsonl");
      const migrating = {
        type: "bootstrap",
        phase: "provision",
        status: "started",
        message: "Upgrading CompozyOS data (0%).",
        resolution: "provision",
        stage: "migrate",
        pct: 0,
      };
      const ready = {
        type: "bootstrap",
        phase: "ready",
        status: "completed",
        message: "Ready",
        resolution: "provision",
        daemon: { origin: "http://127.0.0.1:2123", version: "1.0.0", pid: 42, owned: true },
      };
      const script = `#!/bin/sh\nprintf '%s\\n' '${JSON.stringify(migrating)}' '${JSON.stringify(ready)}'\n`;
      try {
        await writeFile(bundle, script);
        await chmod(bundle, 0o700);
        await writeFile(
          manifest,
          JSON.stringify({
            schema_version: 1,
            asset: "compozy",
            sha256: createHash("sha256").update(script).digest("hex"),
          })
        );
        const runner = new BootstrapRunner({
          bundlePath: bundle,
          manifestPath: manifest,
          logPath,
          minimumRuntime: ">=1.0.0",
          appVersion: "1.0.0",
          channel: "development",
          bootId: "boot-runner",
        });
        const observed: BootstrapEvent[] = [];
        await expect(
          runner.run(async event => {
            observed.push(event);
          })
        ).resolves.toMatchObject({ pid: 42, resolution: "provision" });
        expect(observed[0]).toMatchObject({ stage: "migrate", pct: 0 });
        const records = (await readFile(logPath, "utf8"))
          .trim()
          .split("\n")
          .map(line => JSON.parse(line) as Record<string, unknown>);
        expect(records[0]).toMatchObject({
          boot_id: "boot-runner",
          level: "INFO",
          phase: "provision",
          status: "started",
          resolution: "provision",
          stage: "migrate",
          pct: 0,
        });
        expect(records[1]).not.toHaveProperty("stage");
      } finally {
        await rm(directory, { recursive: true });
      }
    }
  );

  // Invariant: the shell asks the bootstrap to finish once the runtime serves reads, and takes
  // the runtime that event names whatever lifecycle phase it reports.
  it.skipIf(process.platform === "win32")(
    "Should ask for readiness at the serving phase and open on that event",
    async () => {
      const directory = await mkdtemp(join(tmpdir(), "compozy-desktop-bootstrap-runner-"));
      const bundle = join(directory, "compozy");
      const manifest = join(directory, "runtime-manifest.json");
      const ready = {
        type: "bootstrap",
        phase: "ready",
        status: "completed",
        message: "Ready",
        resolution: "start",
        readiness: { phase: "serving", step: "resumeBootInterruptedSessions" },
        daemon: { origin: "http://127.0.0.1:2123", version: "1.0.0", pid: 42, owned: true },
      };
      // The stand-in runtime answers only when it is asked for the serving phase.
      const script = [
        "#!/bin/sh",
        'case "$*" in',
        `  *"--ready-phase serving"*) printf '%s\\n' '${JSON.stringify(ready)}' ;;`,
        "  *) exit 1 ;;",
        "esac",
        "",
      ].join("\n");
      try {
        await writeFile(bundle, script);
        await chmod(bundle, 0o700);
        await writeFile(
          manifest,
          JSON.stringify({
            schema_version: 1,
            asset: "compozy",
            sha256: createHash("sha256").update(script).digest("hex"),
          })
        );
        const runner = new BootstrapRunner({
          bundlePath: bundle,
          manifestPath: manifest,
          logPath: join(directory, "logs", "desktop-bootstrap.jsonl"),
          minimumRuntime: ">=1.0.0",
          appVersion: "1.0.0",
          channel: "development",
          bootId: "boot-runner",
        });
        const observed: BootstrapEvent[] = [];
        const runtime = await runner.run(async event => {
          observed.push(event);
        });
        expect(runtime).toMatchObject({ pid: 42, resolution: "start" });
        expect(observed.at(-1)?.readiness).toEqual(ready.readiness);
      } finally {
        await rm(directory, { recursive: true });
      }
    }
  );

  // Invariant: nothing runs the bundled binary before its integrity check passes, and every
  // attempt checks the file again.
  it.skipIf(process.platform === "win32")(
    "Should report the verified bundle before the spawn and check it again on each attempt",
    async () => {
      const lab = await verifiedBundleLab();
      try {
        await expect(lab.runner.run(async () => undefined)).resolves.toMatchObject({ pid: 42 });
        await expect(lab.runner.run(async () => undefined)).resolves.toMatchObject({ pid: 42 });
        expect(lab.steps()).toEqual(["verified", "spawned", "verified", "spawned"]);

        await appendFile(lab.bundle, "# tampered\n");
        await expect(lab.runner.run(async () => undefined)).rejects.toThrow(/integrity check/u);
        expect(lab.steps()).toEqual(["verified", "spawned", "verified", "spawned"]);
      } finally {
        await lab.dispose();
      }
    }
  );

  it.skipIf(process.platform === "win32")(
    "Should neither report nor spawn the bundle when the attempt is aborted during the check",
    async () => {
      const lab = await verifiedBundleLab();
      const abort = new AbortController();
      try {
        const attempt = lab.runner.run(async () => undefined, abort.signal);
        abort.abort();
        await expect(attempt).rejects.toMatchObject({ name: "AbortError" });
        expect(lab.steps()).toEqual([]);
      } finally {
        await lab.dispose();
      }
    }
  );

  // Invariant: a failed attempt reports the cause that the runtime named, never its log output.
  const failedStart = JSON.stringify({
    type: "bootstrap",
    phase: "start",
    status: "failed",
    message: "open the session database: duplicate column name",
  });
  const logLine = 'time=2026-12-24T10:00:00Z level=WARN msg="a config key is deprecated"';
  it.skipIf(process.platform === "win32").each([
    [
      "the last failed event",
      [`printf '%s\\n' '${failedStart}'`, `echo '${logLine}' >&2`],
      "open the session database: duplicate column name",
    ],
    [
      "the error output of a process that sent no event",
      [`echo '${logLine}' >&2`, "echo 'the runtime cannot read its bundle' >&2"],
      "the runtime cannot read its bundle",
    ],
  ])("Should fail with %s", async (_name, commands, cause) => {
    const lab = await verifiedBundleLab([...commands, "exit 1"]);
    try {
      const failure = lab.runner.run(async () => undefined);
      await expect(failure).rejects.toMatchObject({ message: cause });
    } finally {
      await lab.dispose();
    }
  });

  // Invariant: the bootstrap log keeps the newest events and the file before them, not everything.
  it.skipIf(process.platform === "win32")(
    "Should rotate a full log before it records the next event",
    async () => {
      const lab = await verifiedBundleLab();
      const full = `${"x".repeat(1024 * 1024 - 1)}\n`;
      try {
        await mkdir(dirname(lab.logPath), { recursive: true });
        await writeFile(lab.logPath, full);
        await lab.runner.run(async () => undefined);
        expect((await readFile(`${lab.logPath}.1`, "utf8")) === full).toBe(true);
        const lines = (await readFile(lab.logPath, "utf8")).trim().split("\n");
        expect(lines.map(line => JSON.parse(line) as unknown)).toEqual([
          expect.objectContaining({ boot_id: "boot-runner", phase: "ready" }),
        ]);
      } finally {
        await lab.dispose();
      }
    }
  );
});

/** Installs a stand-in runtime and records the order of its checks and its spawns. */
async function verifiedBundleLab(commands?: readonly string[]) {
  const directory = await mkdtemp(join(tmpdir(), "compozy-desktop-bootstrap-runner-"));
  const bundle = join(directory, "compozy");
  const manifest = join(directory, "runtime-manifest.json");
  const logPath = join(directory, "logs", "desktop-bootstrap.jsonl");
  const ready = {
    type: "bootstrap",
    phase: "ready",
    status: "completed",
    message: "Ready",
    resolution: "start",
    daemon: { origin: "http://127.0.0.1:2123", version: "1.0.0", pid: 42, owned: true },
  };
  const answer = [`printf '%s\\n' '${JSON.stringify(ready)}'`];
  const script = ["#!/bin/sh", ...(commands ?? answer), ""].join("\n");
  await writeFile(bundle, script);
  await chmod(bundle, 0o700);
  await writeFile(
    manifest,
    JSON.stringify({
      schema_version: 1,
      asset: "compozy",
      sha256: createHash("sha256").update(script).digest("hex"),
    })
  );
  const onVerified = vi.fn();
  const runner = new BootstrapRunner({
    bundlePath: bundle,
    manifestPath: manifest,
    logPath,
    minimumRuntime: ">=1.0.0",
    appVersion: "1.0.0",
    channel: "development",
    bootId: "boot-runner",
    onVerified,
  });
  return {
    bundle,
    logPath,
    runner,
    steps: () => {
      const { calls, invocationCallOrder } = vi.mocked(spawn).mock;
      return [
        ...onVerified.mock.invocationCallOrder.map(order => ({ order, step: "verified" })),
        ...invocationCallOrder
          .filter((_, call) => calls[call]?.[0] === bundle)
          .map(order => ({ order, step: "spawned" })),
      ]
        .sort((left, right) => left.order - right.order)
        .map(({ step }) => step);
    },
    dispose: async () => await rm(directory, { recursive: true }),
  };
}
