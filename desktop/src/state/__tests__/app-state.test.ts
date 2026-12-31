import { access, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

import { AppStatePublisher, projectAppUpdateState, readPackageType } from "../app-state";
import type { AppOperationPhase, UpdateOperation } from "../../update/operation-contract";

// Invariant: every published app.json is a complete schema-v2 snapshot of shell and update truth.
// Owner: desktop app-state writer. Canonical suite: app-state.test.ts.
describe("app state publisher", () => {
  it.each([1, 3])("Should retain start attempt %i through readiness publication", async attempt => {
    const home = await mkdtemp(join(tmpdir(), "compozy-app-state-"));
    const path = join(home, "app.json");
    try {
      const publisher = new AppStatePublisher({
        path,
        appVersion: "0.3.0",
        channel: "development",
        startedAt: new Date("2026-08-16T00:00:00Z"),
      });
      await publisher.publish({
        state: "starting",
        stage: "start",
        ...(attempt === 1 ? {} : { attempt }),
      });
      expect(JSON.parse(await readFile(path, "utf8"))).toMatchObject({
        state: "starting",
        stage: "start",
        attempt,
      });
      await publisher.publish({ state: "starting", stage: "ready" });
      expect(JSON.parse(await readFile(path, "utf8"))).toMatchObject({
        state: "starting",
        stage: "ready",
        attempt,
      });
      await publisher.publish({ state: "resolving" });
      expect(JSON.parse(await readFile(path, "utf8"))).not.toHaveProperty("attempt");
      await publisher.publish({ state: "starting", stage: "start" });
      expect(JSON.parse(await readFile(path, "utf8"))).toMatchObject({ attempt: 1 });
    } finally {
      await rm(home, { recursive: true, force: true });
    }
  });

  // Invariant: live boot detail reaches the boot window but never app.json, whose schema is closed.
  it("Should hand live boot detail to the window without recording it", async () => {
    const home = await mkdtemp(join(tmpdir(), "compozy-app-state-"));
    const path = join(home, "app.json");
    const rendered: unknown[] = [];
    try {
      const publisher = new AppStatePublisher({
        path,
        appVersion: "0.3.0",
        channel: "development",
        startedAt: new Date("2026-08-16T00:00:00Z"),
        onPublished: snapshot => rendered.push(snapshot),
      });
      const boot = { wait: "runtime_mutation", owner_pid: 4242 } as const;
      await publisher.publish({ state: "starting", stage: "start", attempt: 1, boot });
      expect(rendered).toEqual([{ state: "starting", stage: "start", attempt: 1, boot }]);
      const record: unknown = JSON.parse(await readFile(path, "utf8"));
      expect(record).toMatchObject({ state: "starting", attempt: 1 });
      expect(record).not.toHaveProperty("boot");
    } finally {
      await rm(home, { recursive: true, force: true });
    }
  });

  // Invariant: in-memory followers see every applied state, even one whose write fails.
  it("Should apply a state to followers even when its write fails", async () => {
    const home = await mkdtemp(join(tmpdir(), "compozy-app-state-"));
    const applied: string[] = [];
    const rendered: string[] = [];
    try {
      // A regular file where the parent directory belongs makes the write fail.
      await writeFile(join(home, "blocked"), "");
      const publisher = new AppStatePublisher({
        path: join(home, "blocked", "app.json"),
        appVersion: "0.3.0",
        channel: "development",
        startedAt: new Date("2026-08-16T00:00:00Z"),
        onApplied: snapshot => applied.push(snapshot.state),
        onPublished: snapshot => rendered.push(snapshot.state),
      });
      await expect(publisher.publish({ state: "disconnected" })).rejects.toThrow();
      expect(applied).toEqual(["disconnected"]);
      expect(rendered).toEqual([]);
      expect(publisher.snapshot().state).toBe("disconnected");
    } finally {
      await rm(home, { recursive: true, force: true });
    }
  });

  it("Should preserve acquired kernel identity across later publications", async () => {
    const home = await mkdtemp(join(tmpdir(), "compozy-app-state-"));
    const path = join(home, "app.json");
    let readable = true;
    try {
      const publisher = new AppStatePublisher({
        path,
        appVersion: "0.3.0",
        channel: "development",
        startedAt: new Date("2026-08-16T00:00:00Z"),
        readProcessToken: async () => {
          if (!readable) throw new Error("procfs denied after startup");
          return "boot-id:12345";
        },
      });
      await publisher.publish({ state: "resolving" });
      readable = false;
      await publisher.publish({ state: "product" });
      const record = JSON.parse(await readFile(path, "utf8"));
      expect(record).toMatchObject({ state: "product", process_token: "boot-id:12345" });
    } finally {
      await rm(home, { recursive: true, force: true });
    }
  });

  it("Should publish timestamp identity when the optional kernel token is unavailable", async () => {
    const home = await mkdtemp(join(tmpdir(), "compozy-app-state-"));
    const path = join(home, "app.json");
    try {
      const publisher = new AppStatePublisher({
        path,
        appVersion: "0.3.0",
        channel: "development",
        startedAt: new Date("2026-08-16T00:00:00Z"),
        readProcessToken: async () => {
          throw new Error("procfs denied");
        },
      });
      await publisher.publish({ state: "resolving" });
      const record = JSON.parse(await readFile(path, "utf8"));
      expect(record).toMatchObject({
        state: "resolving",
        pid: process.pid,
        started_at: "2026-08-16T00:00:00.000Z",
      });
      expect(record.process_token).toBeUndefined();
    } finally {
      await rm(home, { recursive: true, force: true });
    }
  });

  // Invariant: app.json records how the desktop was installed so the daemon picks the right asset.
  it.each([
    { name: "the package-type resource", file: "deb\n", appImage: undefined, expected: "deb" },
    {
      name: "the resource over APPIMAGE",
      file: "pacman",
      appImage: "/a.AppImage",
      expected: "pacman",
    },
    {
      name: "APPIMAGE without a resource",
      file: undefined,
      appImage: "/a.AppImage",
      expected: "appimage",
    },
    {
      name: "nothing when neither is present",
      file: undefined,
      appImage: undefined,
      expected: undefined,
    },
    {
      name: "nothing for an unknown resource value",
      file: "snap\n",
      appImage: "/a.AppImage",
      expected: undefined,
    },
  ])("Should record package type from $name", async ({ file, appImage, expected }) => {
    const home = await mkdtemp(join(tmpdir(), "compozy-app-state-"));
    const path = join(home, "app.json");
    try {
      if (file !== undefined) await writeFile(join(home, "package-type"), file);
      const publisher = new AppStatePublisher({
        path,
        appVersion: "0.3.0",
        channel: "development",
        packageType: await readPackageType(home, appImage ? { APPIMAGE: appImage } : {}),
        startedAt: new Date("2026-08-16T00:00:00Z"),
      });
      await publisher.publish({ state: "resolving" });
      await publisher.publish({ state: "product" });
      const record = JSON.parse(await readFile(path, "utf8"));
      expect(record.schema_version).toBe(2);
      if (expected) expect(record.package_type).toBe(expected);
      else expect(record).not.toHaveProperty("package_type");
    } finally {
      await rm(home, { recursive: true, force: true });
    }
  });

  it.each([
    ["pending", "accepted", undefined],
    ["applying", "applying", "download"],
    ["installer-handoff", "applying", "install"],
    ["restarted", "applying", "start"],
    ["verified", "applying", "ready"],
    ["failed", "failed", undefined],
  ] as const)("Should project app phase %s", (phase, state, uiPhase) => {
    const operation: UpdateOperation = {
      schema_version: 1,
      operation_id: "app-operation",
      revision: 1,
      targets: ["app"],
      active_target: "app",
      percent: phase === "applying" ? 25 : 100,
      app: {
        from_version: "1.0.0",
        to_version: "1.1.0",
        release_tag: "v1.1.0",
        asset: "app.zip",
        digest: "sha256:app",
        attempt_id: "attempt-1",
        phase: phase as AppOperationPhase,
        consecutive_failures: 0,
      },
      holder: null,
      waiting: "",
    };
    expect(projectAppUpdateState(operation)).toMatchObject({
      app_state: state,
      runtime_state: "idle",
      ...(uiPhase ? { phase: uiPhase } : {}),
    });
  });

  it.each([
    ["pending", "accepted", undefined],
    ["downloading", "applying", "download"],
    ["verifying", "applying", "verify"],
    ["swapping", "applying", "install"],
    ["restarting", "applying", "start"],
    ["health-checking", "applying", "ready-check"],
    ["finalized", "applying", "ready"],
    ["rolled-back", "failed", undefined],
    ["failed", "failed", undefined],
    ["phase-of-a-newer-runtime", "applying", undefined],
  ] as const)("Should project runtime phase %s", (phase, state, uiPhase) => {
    const operation: UpdateOperation = {
      schema_version: 1,
      operation_id: "runtime-operation",
      revision: 1,
      targets: ["runtime"],
      active_target: "runtime",
      percent: 50,
      runtime: {
        from_version: "1.0.0",
        to_version: "1.1.0",
        release_tag: "v1.1.0",
        asset: "runtime.tar.gz",
        digest: "sha256:runtime",
        install_method: "desktop-app",
        phase,
        daemon_restarted: false,
      },
      holder: null,
      waiting: "",
    };
    expect(projectAppUpdateState(operation)).toMatchObject({
      app_state: "idle",
      runtime_state: state,
      ...(uiPhase ? { phase: uiPhase } : {}),
    });
  });

  it("Should project idle and staged app states", () => {
    expect(projectAppUpdateState(null)).toEqual({ app_state: "idle", runtime_state: "idle" });
    const operation: UpdateOperation = {
      schema_version: 1,
      operation_id: "staged-operation",
      revision: 1,
      targets: ["app"],
      percent: -1,
      app: {
        from_version: "1.0.0",
        to_version: "1.1.0",
        release_tag: "v1.1.0",
        asset: "app.zip",
        digest: "sha256:app",
        attempt_id: "attempt-1",
        phase: "staged",
        consecutive_failures: 0,
      },
      holder: null,
      waiting: "waiting-for-app",
    };
    expect(projectAppUpdateState(operation)).toMatchObject({ app_state: "staged", percent: -1 });
  });

  it("Should publish product and operation state through one atomic record", async () => {
    const home = await mkdtemp(join(tmpdir(), "compozy-app-state-"));
    const path = join(home, "app.json");
    try {
      const publisher = new AppStatePublisher({
        path,
        appVersion: "0.3.0",
        channel: "development",
        startedAt: new Date("2026-08-16T00:00:00Z"),
      });
      await publisher.setRuntime("0.3.0", true);
      await publisher.setOperation({
        schema_version: 1,
        operation_id: "operation-1",
        revision: 8,
        targets: ["app"],
        active_target: "app",
        percent: 42,
        app: {
          from_version: "0.3.0",
          to_version: "0.3.1",
          release_tag: "v0.3.1",
          asset: "CompozyOS-0.3.1-arm64.zip",
          digest: "sha256:abc",
          attempt_id: "attempt-1",
          phase: "applying",
          consecutive_failures: 0,
        },
        holder: null,
        waiting: "",
      });
      await publisher.publish({ state: "product", origin: "http://127.0.0.1:2123", owned: true });

      const record = JSON.parse(await readFile(path, "utf8")) as Record<string, unknown>;
      expect(record).toEqual({
        schema_version: 2,
        ...(process.platform === "linux"
          ? { process_token: expect.stringMatching(/^[a-f0-9-]+:[0-9]+$/) }
          : {}),
        pid: process.pid,
        started_at: "2026-08-16T00:00:00.000Z",
        app_version: "0.3.0",
        channel: "development",
        diagnostic_report: {
          schema_version: 1,
          boot_id: expect.any(String),
          boot_phase: "product",
          app_version: "0.3.0",
          runtime_version: "0.3.0",
          runtime_owned: true,
          current_error: null,
          previous_crash: null,
        },
        state: "product",
        origin: "http://127.0.0.1:2123",
        owned: true,
        update: {
          app_state: "applying",
          runtime_state: "idle",
          app_available: "0.3.1",
          operation_id: "operation-1",
          phase: "download",
          percent: 42,
        },
      });
    } finally {
      await rm(home, { recursive: true, force: true });
    }
  });

  it("Should project live runtime operation truth", async () => {
    const home = await mkdtemp(join(tmpdir(), "compozy-runtime-state-"));
    const path = join(home, "app.json");
    try {
      const publisher = new AppStatePublisher({
        path,
        appVersion: "0.3.0",
        channel: "development",
        startedAt: new Date("2026-08-16T00:00:00Z"),
      });
      await publisher.setOperation({
        schema_version: 1,
        operation_id: "operation-runtime",
        revision: 3,
        targets: ["runtime"],
        active_target: "runtime",
        percent: 35,
        runtime: {
          from_version: "0.3.0",
          to_version: "0.3.1",
          release_tag: "v0.3.1",
          asset: "compozy-darwin-arm64.tar.gz",
          digest: "sha256:def",
          install_method: "desktop-app",
          phase: "downloading",
          daemon_restarted: false,
        },
        holder: null,
        waiting: "",
      });
      await publisher.publish({ state: "updating", target: "runtime" });

      const record = JSON.parse(await readFile(path, "utf8")) as Record<string, unknown>;
      expect(record.update).toEqual({
        app_state: "idle",
        runtime_state: "applying",
        runtime_available: "0.3.1",
        operation_id: "operation-runtime",
        phase: "download",
        percent: 35,
      });
    } finally {
      await rm(home, { recursive: true, force: true });
    }
  });

  it("Should surface upgrade failure step in diagnosticReport", async () => {
    const home = await mkdtemp(join(tmpdir(), "compozy-app-state-"));
    const path = join(home, "app.json");
    try {
      const publisher = new AppStatePublisher({
        path,
        appVersion: "0.9.0",
        channel: "development",
        startedAt: new Date("2026-12-08T00:00:00Z"),
      });
      await publisher.publish({
        state: "error",
        error: {
          code: "database_upgrade_failed",
          safe_message: "Your data is safe and unchanged.",
          log_path: "desktop-bootstrap.jsonl",
          step: "step_4_convert",
        },
      });
      expect(publisher.diagnosticReport().current_error).toEqual({
        code: "database_upgrade_failed",
        safe_message: "Your data is safe and unchanged.",
        step: "step_4_convert",
      });
    } finally {
      await rm(home, { recursive: true, force: true });
    }
  });

  it("ignores a late marker from Windows sign-out but reports a later crash", async () => {
    const home = await mkdtemp(join(tmpdir(), "compozy-end-session-"));
    try {
      const startupMarker = join(home, "desktop-startup.json");
      const create = (bootId: string) =>
        AppStatePublisher.create({
          path: join(home, "app.json"),
          startupMarker,
          bootId,
          appVersion: "1",
          channel: "development",
          startedAt: new Date(),
        });
      const current = await create("ending");
      const late = await readFile(startupMarker);
      current.sessionEnded();
      await expect(access(startupMarker)).rejects.toMatchObject({ code: "ENOENT" });
      await writeFile(startupMarker, late);
      const next = await create("next");
      expect(next.diagnosticReport().previous_crash).toBeNull();
      const recovered = await create("recovered");
      expect(recovered.diagnosticReport().previous_crash?.boot_id).toBe("next");
    } finally {
      await rm(home, { recursive: true, force: true });
    }
  });

  it("Should recover an unclean prior launch and clear the marker on clean shutdown", async () => {
    const home = await mkdtemp(join(tmpdir(), "compozy-startup-marker-"));
    const path = join(home, "app.json");
    const marker = join(home, "desktop-startup.json");
    try {
      const crashed = await AppStatePublisher.create({
        path,
        startupMarker: marker,
        appVersion: "0.3.0",
        channel: "development",
        startedAt: new Date("2026-08-16T00:00:00Z"),
        bootId: "boot-crashed",
      });
      await crashed.publish({ state: "starting", stage: "start", attempt: 1 });

      const recovered = await AppStatePublisher.create({
        path,
        startupMarker: marker,
        appVersion: "0.3.0",
        channel: "development",
        startedAt: new Date("2026-08-16T00:01:00Z"),
        bootId: "boot-current",
      });
      expect(recovered.diagnosticReport().previous_crash).toEqual({
        boot_id: "boot-crashed",
        boot_phase: "starting",
        started_at: "2026-08-16T00:00:00.000Z",
      });
      const publication = recovered.publish({ state: "product" });
      await recovered.markCleanShutdown();
      await publication;
      await expect(access(marker)).rejects.toMatchObject({ code: "ENOENT" });
      const cleanRecord = await readFile(path, "utf8");
      await recovered.publish({ state: "disconnected" });
      await recovered.setRuntime("0.3.1", true);
      await recovered.setOperation(null);
      expect(await readFile(path, "utf8")).toBe(cleanRecord);
      await expect(access(marker)).rejects.toMatchObject({ code: "ENOENT" });
    } finally {
      await rm(home, { recursive: true, force: true });
    }
  });
});
