import { mkdtemp, rename, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { afterEach, describe, expect, it, vi } from "vitest";

import { AppUpdateConsumer, type AppUpdateTransitions } from "../app-update-consumer";
import type { AppUpdateInstaller } from "../electron-installer";
import { isPackageInstallRefusal, PackageInstallError } from "../electron-installer-policy";
import type { AppOperationPhase, UpdateOperation } from "../operation-contract";
import { OperationWatcher } from "../operation-watcher";
import { updateRestart } from "../../window/unload-prompt";

function stagedOperation(): UpdateOperation {
  return {
    schema_version: 1,
    operation_id: "operation-1",
    revision: 3,
    targets: ["app"],
    percent: -1,
    app: {
      from_version: "1.0.0",
      to_version: "1.1.0",
      release_tag: "v1.1.0",
      asset: "CompozyOS-1.1.0-arm64.zip",
      digest: "sha256:abc",
      attempt_id: "attempt-1",
      phase: "staged",
      consecutive_failures: 0,
    },
    holder: null,
    waiting: "waiting-for-app",
  };
}

function nextOperation(
  operation: UpdateOperation,
  phase: AppOperationPhase = operation.app?.phase ?? "staged",
  percent = operation.percent,
  watchdogDeadline = operation.app?.watchdog_deadline
): UpdateOperation {
  if (!operation.app) throw new Error("Test operation requires the app track.");
  return {
    ...operation,
    revision: operation.revision + 1,
    active_target: "app",
    percent,
    app: {
      ...operation.app,
      phase,
      ...(watchdogDeadline ? { watchdog_deadline: watchdogDeadline } : {}),
    },
    holder: {
      pid: process.pid,
      pid_start_time: "2026-08-16T00:00:00Z",
      surface: "shell",
      executor_generation: "test",
      lease_expires_at: "2026-08-16T01:00:00Z",
    },
    waiting: "",
  };
}

// Invariant: Update Operation transitions fence every irreversible installer side effect.
// Owner: desktop app-update consumer. Canonical suite: app-update-consumer.test.ts.
describe("app update consumer", () => {
  afterEach(() => vi.useRealTimers());
  it.each([true, false])("Should renew the lease until the restart answer is %s", async leave => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-08-16T00:00:00Z"));
    const answer = Promise.withResolvers<boolean>();
    const confirmRestart = vi.fn(() => answer.promise);
    let current = stagedOperation();
    const next = () => (current = nextOperation(current));
    const phase = vi.fn(
      async (transition: Parameters<AppUpdateTransitions["phase"]>[0]) =>
        (current = nextOperation(
          current,
          transition.phase,
          transition.percent,
          transition.watchdogDeadline instanceof Date
            ? transition.watchdogDeadline.toISOString()
            : undefined
        ))
    );
    const renew = vi.fn(
      async (_identity: Parameters<AppUpdateTransitions["renew"]>[0], deadline?: Date) =>
        (current = nextOperation(current, undefined, undefined, deadline?.toISOString()))
    );
    const fence = vi.fn(async () => current);
    const quitAndInstall = vi.fn(async () => {});
    const onError = vi.fn();
    const consumer = new AppUpdateConsumer({
      currentVersion: "1.0.0",
      transitions: {
        acquire: async () => next(),
        recover: async () => next(),
        renew,
        fence,
        phase,
        progress: async () => next(),
        verifyArtifact: async () => next(),
      },
      installer: {
        download: async () => ({ artifactPath: "/tmp/app.zip", version: "1.1.0" }),
        prepareInstall: async () => {},
        quitAndInstall,
      },
      confirmRestart,
      onError,
    });
    const handling = consumer.handle(current);

    await vi.advanceTimersByTimeAsync(365_000);
    expect(confirmRestart).toHaveBeenCalledOnce();
    expect(fence).toHaveBeenCalledOnce();
    expect(renew).toHaveBeenCalledTimes(12);
    expect(quitAndInstall).not.toHaveBeenCalled();
    expect(current.app?.phase).toBe("installer-handoff");
    const renewed = current.revision;
    answer.resolve(leave);
    expect(await handling).toBe(true);
    expect(onError).not.toHaveBeenCalled();
    if (leave) {
      expect(quitAndInstall).toHaveBeenCalledOnce();
      // The operation watcher can read the journal again before Electron exits.
      await consumer.handle(current);
      await vi.advanceTimersByTimeAsync(299_999);
      expect(current.app?.phase).toBe("installer-handoff");
      expect(current.app?.watchdog_deadline).toBe("2026-08-16T00:11:05.000Z");
      expect(fence).toHaveBeenLastCalledWith(
        expect.objectContaining({ revision: current.revision })
      );
      expect(renew).toHaveBeenLastCalledWith(
        expect.objectContaining({ revision: renewed }),
        new Date("2026-08-16T00:11:05Z")
      );
      await vi.advanceTimersByTimeAsync(30);
      expect(phase.mock.calls.at(-1)?.[0]).toMatchObject({
        phase: "failed",
        incrementFailures: true,
      });
    } else {
      expect(quitAndInstall).not.toHaveBeenCalled();
      const last = phase.mock.calls.at(-1)?.[0];
      expect(last).toMatchObject({
        revision: renewed,
        phase: "failed",
        lastError: expect.stringContaining("Restart deferred"),
        watchdogDeadline: "clear",
      });
      expect(last?.incrementFailures).not.toBe(true);
    }
    consumer.stop();
  });

  it("Should journal applying and verify the artifact before installer handoff", async () => {
    const calls: string[] = [];
    let acquireIdentity: Parameters<AppUpdateTransitions["acquire"]>[0] | null = null;
    const phaseTransitions: Parameters<AppUpdateTransitions["phase"]>[0][] = [];
    let verifyRequest: {
      identity: Parameters<AppUpdateTransitions["verifyArtifact"]>[0];
      attemptId: string;
      artifactPath: string;
    } | null = null;
    const transitions: AppUpdateTransitions = {
      async acquire(identity) {
        calls.push("acquire");
        acquireIdentity = identity;
        current = nextOperation(stagedOperation());
        return current;
      },
      async recover() {
        throw new Error("unexpected recover");
      },
      async renew() {
        calls.push("renew");
        return current;
      },
      async phase(transition) {
        calls.push(`phase:${transition.phase}`);
        phaseTransitions.push(transition);
        const base = current;
        current = nextOperation(
          base,
          transition.phase,
          transition.percent,
          transition.watchdogDeadline instanceof Date
            ? transition.watchdogDeadline.toISOString()
            : undefined
        );
        return current;
      },
      async progress(_identity, percent) {
        calls.push(`progress:${percent}`);
        current = nextOperation(current, "applying", percent);
        return current;
      },
      async verifyArtifact(identity, attemptId, artifactPath) {
        calls.push("verify-artifact");
        verifyRequest = { identity, attemptId, artifactPath };
        current = nextOperation(current, "applying", 100);
        return current;
      },
      async fence() {
        calls.push("fence");
        return current;
      },
    };
    let current = stagedOperation();
    let finishInstall!: () => void;
    const installFinished = new Promise<void>(resolve => {
      finishInstall = resolve;
    });
    const installer: AppUpdateInstaller = {
      async download(_operation, onProgress) {
        calls.push("download");
        await onProgress(50);
        return { artifactPath: "/tmp/CompozyOS-1.1.0-arm64.zip", version: "1.1.0" };
      },
      async quitAndInstall() {
        calls.push("quit-and-install:start");
        await installFinished;
        calls.push("quit-and-install:complete");
      },
      async prepareInstall() {},
    };
    const consumer = new AppUpdateConsumer({
      currentVersion: "1.0.0",
      transitions,
      installer,
      now: () => new Date("2026-08-16T00:00:00Z"),
      onError: error => {
        throw error;
      },
    });

    const handling = consumer.handle(current);
    await expect.poll(() => calls.at(-1)).toBe("quit-and-install:start");
    expect(calls).not.toContain("quit-and-install:complete");
    finishInstall();
    await handling;
    consumer.stop();

    expect(calls).toEqual([
      "acquire",
      "phase:applying",
      "download",
      "progress:50",
      "verify-artifact",
      "phase:installer-handoff",
      "fence",
      "quit-and-install:start",
      "quit-and-install:complete",
    ]);
    expect(acquireIdentity).toEqual({
      operationId: "operation-1",
      revision: 3,
      executorGeneration: expect.any(String),
    });
    expect(phaseTransitions[0]).toMatchObject({
      operationId: "operation-1",
      revision: 4,
      phase: "applying",
      percent: 0,
      watchdogDeadline: new Date("2026-08-16T00:10:00Z"),
    });
    expect(verifyRequest).toMatchObject({
      identity: { operationId: "operation-1", executorGeneration: expect.any(String) },
      attemptId: "attempt-1",
      artifactPath: "/tmp/CompozyOS-1.1.0-arm64.zip",
    });
    expect(phaseTransitions.at(-1)).toMatchObject({
      operationId: "operation-1",
      phase: "installer-handoff",
      percent: 100,
      watchdogDeadline: new Date("2026-08-16T00:05:00Z"),
    });
  });

  it.each([true, false])(
    "Should acknowledge a download failure only after journaling it (%s)",
    async journalSucceeds => {
      const phases: AppOperationPhase[] = [];
      let current = stagedOperation();
      const transitions: AppUpdateTransitions = {
        async acquire() {
          current = nextOperation(current);
          return current;
        },
        async recover() {
          throw new Error("unexpected recover");
        },
        async renew() {
          return current;
        },
        async phase(transition) {
          phases.push(transition.phase);
          if (transition.phase === "failed" && !journalSucceeds)
            throw new Error("journal unavailable");
          current = nextOperation(current, transition.phase, transition.percent);
          return current;
        },
        async progress() {
          throw new Error("unexpected progress");
        },
        async verifyArtifact() {
          throw new Error("unexpected verification");
        },
        async fence() {
          throw new Error("unexpected fence");
        },
      };
      const failures: Error[] = [];
      const consumer = new AppUpdateConsumer({
        currentVersion: "1.0.0",
        transitions,
        installer: {
          async download() {
            throw new Error("injected download failure");
          },
          async quitAndInstall() {
            throw new Error("unexpected install");
          },
          async prepareInstall() {},
        },
        onError: error => failures.push(error),
      });

      const accepted = await consumer.handle(current);
      consumer.stop();

      expect(phases).toEqual(["applying", "failed"]);
      expect(accepted).toBe(journalSucceeds);
      expect(failures).toHaveLength(1);
      expect(failures[0]?.message).toBe(
        journalSucceeds
          ? "injected download failure"
          : "The app update failed and its outcome could not be journaled."
      );
    }
  );

  it("Should recover an expired staged lease before installing", async () => {
    const calls: string[] = [];
    let current = nextOperation(stagedOperation());
    current = {
      ...current,
      holder: { ...current.holder!, lease_expires_at: "2026-08-16T09:59:00Z" },
    };
    const transitions: AppUpdateTransitions = {
      async acquire() {
        throw new Error("unexpected acquire");
      },
      async recover() {
        calls.push("recover");
        current = nextOperation(current);
        return current;
      },
      async renew() {
        return current;
      },
      async phase(transition) {
        calls.push(`phase:${transition.phase}`);
        current = nextOperation(current, transition.phase, transition.percent);
        return current;
      },
      async progress(_identity, percent) {
        current = nextOperation(current, "applying", percent);
        return current;
      },
      async verifyArtifact() {
        calls.push("verify-artifact");
        return current;
      },
      async fence() {
        calls.push("fence");
        return current;
      },
    };
    const consumer = new AppUpdateConsumer({
      currentVersion: "1.0.0",
      transitions,
      installer: {
        async download() {
          calls.push("download");
          return { artifactPath: "/tmp/CompozyOS-1.1.0-arm64.zip", version: "1.1.0" };
        },
        async quitAndInstall() {
          calls.push("quit-and-install");
        },
        async prepareInstall() {},
      },
      now: () => new Date("2026-08-16T10:00:00Z"),
      onError: error => {
        throw error;
      },
    });

    await consumer.handle(current);
    consumer.stop();

    expect(calls).toEqual([
      "recover",
      "phase:applying",
      "download",
      "verify-artifact",
      "phase:installer-handoff",
      "fence",
      "quit-and-install",
    ]);
  });

  // Invariant: each progress report starts a process, so a download reports steps and its end.
  // Owner: desktop update consumer. Canonical suite: app-update-consumer.test.ts.
  it("Should report download progress in steps and not for each event", async () => {
    let seconds = 0;
    const reported: number[] = [];
    let current = stagedOperation();
    const next = () => (current = nextOperation(current));
    const consumer = new AppUpdateConsumer({
      currentVersion: "1.0.0",
      transitions: {
        acquire: async () => next(),
        recover: async () => next(),
        renew: async () => next(),
        fence: async () => next(),
        phase: async transition =>
          (current = nextOperation(current, transition.phase, transition.percent)),
        progress: async (_identity, percent) => {
          reported.push(percent);
          return next();
        },
        verifyArtifact: async () => next(),
      },
      installer: {
        async download(_operation, onProgress) {
          for (const [at, percent] of [
            [0, 0],
            [0, 1],
            [0, 5],
            [1, 5],
            [2, 8],
            [5, 8],
            [6, 9],
            [7, 13],
            [7, 99],
            [7, 100],
            [7, 100],
          ] as const) {
            seconds = at;
            await onProgress(percent);
          }
          return { artifactPath: "/tmp/app.zip", version: "1.1.0" };
        },
        async prepareInstall() {},
        async quitAndInstall() {},
      },
      now: () => new Date(Date.UTC(2026, 7, 16, 0, 0, seconds)),
      onError: error => {
        throw error;
      },
    });
    await consumer.handle(current);
    consumer.stop();
    expect(reported).toEqual([5, 8, 13, 99, 100]);
  });

  // Invariant: an installer deadline settles the operation and a late I/O completion cannot install.
  // Owner: desktop update consumer. Canonical suite: app-update-consumer.test.ts.
  it.each(["download", "progressing-download", "download-limit", "handoff"] as const)(
    "Should fail a stalled %s and fence its late completion",
    async step => {
      vi.useFakeTimers();
      let current = stagedOperation();
      let release!: () => void;
      const blocked = new Promise<void>(resolve => {
        release = resolve;
      });
      const phases: AppOperationPhase[] = [];
      const errors: Error[] = [];
      let signal: AbortSignal | undefined;
      let progress: ((percent: number) => Promise<void>) | undefined;
      let lastError: string | undefined;
      let installs = 0;
      const transitions: AppUpdateTransitions = {
        async acquire() {
          current = nextOperation(current);
          return current;
        },
        async recover() {
          throw new Error("unexpected recovery");
        },
        async renew() {
          current = nextOperation(current);
          return current;
        },
        async phase(transition) {
          phases.push(transition.phase);
          lastError = transition.lastError;
          current = nextOperation(current, transition.phase, transition.percent);
          return current;
        },
        async progress() {
          return current;
        },
        async verifyArtifact() {
          return current;
        },
        async fence() {
          return current;
        },
      };
      const consumer = new AppUpdateConsumer({
        currentVersion: "1.0.0",
        transitions,
        installer: {
          async download(_operation, onProgress, cancellation) {
            if (step !== "handoff") {
              progress = onProgress;
              signal = cancellation;
              await blocked;
            }
            return { artifactPath: "/tmp/CompozyOS-1.1.0-arm64.zip", version: "1.1.0" };
          },
          async prepareInstall(cancellation) {
            if (step === "handoff") {
              signal = cancellation;
              await blocked;
            }
          },
          async quitAndInstall() {
            installs++;
          },
        },
        onError: error => errors.push(error),
      });
      const handling = consumer.handle(current);
      await vi.advanceTimersByTimeAsync(0);
      if (step === "progressing-download") {
        for (let percent = 1; percent <= 3; percent++) {
          await vi.advanceTimersByTimeAsync(45_000);
          await progress!(percent);
          expect(current.app?.phase).toBe("applying");
          expect(signal?.aborted).toBe(false);
        }
        // A repeated percentage is not a download heartbeat.
        await vi.advanceTimersByTimeAsync(45_000);
        await progress!(3);
        await vi.advanceTimersByTimeAsync(15_001);
      } else if (step === "download-limit") {
        // Real progress cannot extend the absolute ten-minute ceiling.
        for (let percent = 1; percent < 20; percent++) {
          await vi.advanceTimersByTimeAsync(30_000);
          await progress!(percent);
          expect(current.app?.phase).toBe("applying");
        }
        await vi.advanceTimersByTimeAsync(30_001);
      } else {
        await vi.advanceTimersByTimeAsync((step === "download" ? 1 : 5) * 60 * 1000 + 1);
      }
      expect(current.app?.phase).toBe("failed");
      expect(signal?.aborted).toBe(true);
      expect(errors).toHaveLength(1);
      expect(lastError).toBe(
        step === "handoff"
          ? "The app installer did not become ready. Retry the update."
          : "The app update download timed out. Retry the update."
      );
      release();
      await handling;
      await vi.advanceTimersByTimeAsync(0);
      expect(installs).toBe(0);
      expect(phases.at(-1)).toBe("failed");
      consumer.stop();
    }
  );

  // Invariant: a failed download journals the network error it hit, not a generic install failure.
  // Owner: desktop update consumer. Canonical suite: app-update-consumer.test.ts.
  it.each([
    [
      "the download",
      new Error("net::ERR_CONNECTION_RESET"),
      "The app update could not be downloaded. The connection failed with " +
        "net::ERR_CONNECTION_RESET. Check your network connection, then retry the update.",
    ],
    [
      "the feed and the recorded release",
      new AggregateError(
        [new Error("net::ERR_CONNECTION_CLOSED"), new Error("net::ERR_NAME_NOT_RESOLVED")],
        "The update feed was not usable and the recorded app release failed " +
          "(net::ERR_CONNECTION_CLOSED; net::ERR_NAME_NOT_RESOLVED)."
      ),
      "The app update could not be downloaded. The connection failed with " +
        "net::ERR_NAME_NOT_RESOLVED. Check your network connection, then retry the update.",
    ],
    [
      "the recorded release after the feed",
      new AggregateError(
        [new Error("net::ERR_CONNECTION_CLOSED"), new Error("ENOSPC: no space left on device")],
        "The update feed was not usable and the recorded app release failed " +
          "(net::ERR_CONNECTION_CLOSED; ENOSPC: no space left on device)."
      ),
      "The app update could not be installed.",
    ],
    [
      "the installer",
      new Error("Squirrel rejected the bundle"),
      "The app update could not be installed.",
    ],
  ])("Should journal why %s failed", async (_source, failure, expected) => {
    let current = stagedOperation();
    const failures: { lastError?: string; incrementFailures?: boolean }[] = [];
    const errors: Error[] = [];
    const transitions: AppUpdateTransitions = {
      async acquire() {
        current = nextOperation(current);
        return current;
      },
      async recover() {
        throw new Error("unexpected recovery");
      },
      async renew() {
        return current;
      },
      async phase(transition) {
        if (transition.phase === "failed") failures.push(transition);
        current = nextOperation(current, transition.phase, transition.percent);
        return current;
      },
      async progress() {
        return current;
      },
      async verifyArtifact() {
        return current;
      },
      async fence() {
        return current;
      },
    };
    const consumer = new AppUpdateConsumer({
      currentVersion: "1.0.0",
      transitions,
      installer: {
        async download() {
          throw failure;
        },
        async prepareInstall() {},
        async quitAndInstall() {
          throw new Error("unexpected install");
        },
      },
      onError: error => errors.push(error),
    });
    await consumer.handle(current);
    expect(failures).toEqual([
      expect.objectContaining({ lastError: expected, incrementFailures: true }),
    ]);
    expect(errors).toEqual([failure]);
    consumer.stop();
  });

  // Invariant: a deb/pacman package installs before the restart is confirmed. A refusal fails
  // its attempt, leaves no handoff, never closes the window, and a later Install starts again.
  // Owner: desktop app-update consumer. Canonical suite: app-update-consumer.test.ts.
  it("Should fail a refused package install and install again on the next attempt", async () => {
    let current = stagedOperation();
    const failures: Parameters<AppUpdateTransitions["phase"]>[0][] = [];
    const errors: Error[] = [];
    const steps: string[] = [];
    const installPackage = vi
      .fn<(signal: AbortSignal) => Promise<void>>()
      .mockImplementationOnce(async () => {
        steps.push("install refused");
        throw new PackageInstallError(new Error("Command pkexec dpkg exited with code 126"));
      })
      .mockImplementationOnce(async () => {
        steps.push("install");
      });
    const quitAndInstall = vi.fn(async () => {
      steps.push("restart");
    });
    // The shell's real restart confirmation; the product window records its close request.
    const restart = updateRestart(
      () => ({
        async requestClose() {
          steps.push("window closed");
          return true;
        },
      }),
      async () => {},
      () => {}
    );
    const consumer = new AppUpdateConsumer({
      currentVersion: "1.0.0",
      transitions: {
        acquire: async () => (current = nextOperation(current)),
        recover: async () => (current = nextOperation(current)),
        renew: async () => current,
        fence: async () => current,
        async phase(transition) {
          if (transition.phase === "failed") failures.push(transition);
          return (current = nextOperation(current, transition.phase, transition.percent));
        },
        progress: async () => current,
        verifyArtifact: async () => current,
      },
      installer: {
        download: async () => ({ artifactPath: "/tmp/app.deb", version: "1.1.0" }),
        prepareInstall: async () => {},
        installPackage,
        quitAndInstall,
      },
      confirmRestart: restart.confirmRestart,
      onError: error => errors.push(error),
    });

    expect(await consumer.handle(current)).toBe(true);
    expect(steps).toEqual(["install refused"]);
    expect(restart.releaseAfterError()).toBe(false);
    expect(failures).toEqual([
      expect.objectContaining({
        phase: "failed",
        lastError:
          "The system package install did not complete: Command pkexec dpkg exited with code 126. " +
          "Retry the update or install the package manually.",
        incrementFailures: true,
        watchdogDeadline: "clear",
      }),
    ]);
    expect(errors).toEqual([expect.any(PackageInstallError)]);

    // The operator presses Install again: the daemon stages a new attempt.
    current = { ...stagedOperation(), operation_id: "operation-2" };
    expect(await consumer.handle(current)).toBe(true);
    expect(steps).toEqual(["install refused", "install", "window closed", "restart"]);
    expect(failures).toHaveLength(1);
    consumer.stop();
  });

  // Invariant: a package command that outlives its deadline keeps the lease and records nothing
  // until it really exits; its real exit is the journaled outcome.
  // Owner: desktop app-update consumer. Canonical suite: app-update-consumer.test.ts.
  it("Should keep the lease and journal only the real exit of a package install", async () => {
    vi.useFakeTimers();
    let current = stagedOperation();
    const failures: Parameters<AppUpdateTransitions["phase"]>[0][] = [];
    const renew = vi.fn(async () => current);
    const exit = Promise.withResolvers<void>();
    let aborted = false;
    const consumer = new AppUpdateConsumer({
      currentVersion: "1.0.0",
      transitions: {
        acquire: async () => (current = nextOperation(current)),
        recover: async () => (current = nextOperation(current)),
        renew,
        fence: async () => current,
        async phase(transition) {
          if (transition.phase === "failed") failures.push(transition);
          return (current = nextOperation(current, transition.phase, transition.percent));
        },
        progress: async () => current,
        verifyArtifact: async () => current,
      },
      installer: {
        download: async () => ({ artifactPath: "/tmp/app.deb", version: "1.1.0" }),
        prepareInstall: async () => {},
        async installPackage(signal) {
          signal.addEventListener("abort", () => (aborted = true), { once: true });
          // The authenticated root command ignores the signal and exits later.
          await exit.promise;
          throw new PackageInstallError(new Error("Command pkexec dpkg exited with code 1"));
        },
        quitAndInstall: async () => {},
      },
      onError: () => {},
    });

    const handling = consumer.handle(current);
    await vi.advanceTimersByTimeAsync(6 * 60 * 1000);
    expect(aborted).toBe(true);
    expect(failures).toEqual([]);
    expect(renew.mock.calls.length).toBeGreaterThanOrEqual(12);

    exit.resolve();
    await handling;
    expect(failures).toEqual([
      expect.objectContaining({
        lastError:
          "The system package install did not complete: Command pkexec dpkg exited with code 1. " +
          "Retry the update or install the package manually.",
        incrementFailures: true,
      }),
    ]);
    consumer.stop();
  });

  // Invariant: a quit during an elevated package install waits for the command to exit and for
  // its real outcome to be journaled; a success during the quit skips the restart.
  // Owner: desktop app-update consumer. Canonical suite: app-update-consumer.test.ts.
  it.each([
    ["refused", false],
    ["installed", true],
  ])("Should hold a quit until a %s package install is journaled", async (_case, succeeds) => {
    let current = stagedOperation();
    const journal: string[] = [];
    const started = Promise.withResolvers<void>();
    const exit = Promise.withResolvers<void>();
    const confirmRestart = vi.fn(async () => true);
    const quitAndInstall = vi.fn(async () => {});
    const consumer = new AppUpdateConsumer({
      currentVersion: "1.0.0",
      transitions: {
        acquire: async () => (current = nextOperation(current)),
        recover: async () => (current = nextOperation(current)),
        renew: async () => current,
        fence: async () => current,
        async phase(transition) {
          journal.push(transition.phase);
          return (current = nextOperation(current, transition.phase, transition.percent));
        },
        progress: async () => current,
        verifyArtifact: async () => current,
      },
      installer: {
        download: async () => ({ artifactPath: "/tmp/app.deb", version: "1.1.0" }),
        prepareInstall: async () => {},
        async installPackage() {
          started.resolve();
          await exit.promise;
          if (!succeeds) {
            throw new PackageInstallError(new Error("Command pkexec dpkg exited with code 126"));
          }
        },
        quitAndInstall,
      },
      confirmRestart,
      onError: () => journal.push("error reported"),
    });

    const handling = consumer.handle(current);
    await started.promise;
    let quitDone = false;
    const quitting = consumer.whenPackageInstallSettled().then(() => {
      quitDone = true;
      return [...journal];
    });
    expect(quitDone).toBe(false);
    expect(journal).toEqual(["applying", "installer-handoff"]);

    exit.resolve();
    const journalAtQuit = await quitting;
    await handling;
    if (succeeds) {
      // The installed package is verified by the next launch; nothing asks to restart now.
      expect(journalAtQuit).toEqual(["applying", "installer-handoff"]);
      expect(confirmRestart).not.toHaveBeenCalled();
      expect(quitAndInstall).not.toHaveBeenCalled();
    } else {
      expect(journalAtQuit).toEqual(["applying", "installer-handoff", "failed", "error reported"]);
    }
    // Nothing remains for a later quit to wait on.
    await consumer.whenPackageInstallSettled();
    consumer.stop();
  });

  // Invariant: a quit before the package step starts never runs the privileged command later;
  // the attempt ends as an interrupted install that consumes no failure budget.
  // Owner: desktop app-update consumer. Canonical suite: app-update-consumer.test.ts.
  it("Should never start a package install after a quit during the download", async () => {
    let current = stagedOperation();
    const failures: Parameters<AppUpdateTransitions["phase"]>[0][] = [];
    const downloading = Promise.withResolvers<void>();
    const finishDownload = Promise.withResolvers<void>();
    const installPackage = vi.fn(async () => {});
    const consumer = new AppUpdateConsumer({
      currentVersion: "1.0.0",
      transitions: {
        acquire: async () => (current = nextOperation(current)),
        recover: async () => (current = nextOperation(current)),
        renew: async () => current,
        fence: async () => current,
        async phase(transition) {
          if (transition.phase === "failed") failures.push(transition);
          return (current = nextOperation(current, transition.phase, transition.percent));
        },
        progress: async () => current,
        verifyArtifact: async () => current,
      },
      installer: {
        async download() {
          downloading.resolve();
          await finishDownload.promise;
          return { artifactPath: "/tmp/app.deb", version: "1.1.0" };
        },
        prepareInstall: async () => {},
        installPackage,
        quitAndInstall: async () => {},
      },
      confirmRestart: async () => true,
      onError: () => {},
    });

    const handling = consumer.handle(current);
    await downloading.promise;
    await consumer.quit();
    finishDownload.resolve();
    await handling;

    expect(installPackage).not.toHaveBeenCalled();
    expect(failures).toEqual([
      expect.objectContaining({
        lastError: "The previous app install did not complete.",
        watchdogDeadline: "clear",
      }),
    ]);
    expect(failures[0]?.incrementFailures).not.toBe(true);
  });

  it("Should not hold a quit for an install without a package step", async () => {
    const consumer = new AppUpdateConsumer({
      currentVersion: "1.0.0",
      transitions: {} as AppUpdateTransitions,
      installer: {} as AppUpdateInstaller,
      onError: () => {},
    });
    await expect(consumer.whenPackageInstallSettled()).resolves.toBeUndefined();
  });

  // Invariant: a refused install is journaled even when its lease lapsed during the prompt, and an
  // unjournaled refusal keeps its classification so the shell never quits for it.
  // Owner: desktop app-update consumer. Canonical suite: app-update-consumer.test.ts.
  it.each([
    ["recovers the lapsed lease", true],
    ["cannot recover it", false],
  ])(
    "Should journal a refusal whose lease lapsed when the consumer %s",
    async (_case, recoverable) => {
      let current = stagedOperation();
      let fenced = true;
      const failures: Parameters<AppUpdateTransitions["phase"]>[0][] = [];
      const errors: Error[] = [];
      const recover = vi.fn(async () => {
        if (!recoverable) throw new Error("update: executor fenced");
        fenced = false;
        return (current = nextOperation(current));
      });
      const consumer = new AppUpdateConsumer({
        currentVersion: "1.0.0",
        transitions: {
          acquire: async () => (current = nextOperation(current)),
          recover,
          renew: async () => current,
          fence: async () => current,
          async phase(transition) {
            if (transition.phase === "failed") {
              if (fenced) throw new Error("update: executor fenced");
              failures.push(transition);
            }
            return (current = nextOperation(current, transition.phase, transition.percent));
          },
          progress: async () => current,
          verifyArtifact: async () => current,
        },
        installer: {
          download: async () => ({ artifactPath: "/tmp/app.deb", version: "1.1.0" }),
          prepareInstall: async () => {},
          async installPackage() {
            throw new PackageInstallError(new Error("Command pkexec dpkg exited with code 126"));
          },
          quitAndInstall: async () => {},
        },
        onError: error => errors.push(error),
      });

      await consumer.handle(current);
      expect(recover).toHaveBeenCalledOnce();
      expect(failures).toHaveLength(recoverable ? 1 : 0);
      expect(errors).toHaveLength(1);
      expect(isPackageInstallRefusal(errors[0])).toBe(true);
      consumer.stop();
    }
  );

  // Invariant: an unchanged staged journal is retried after a transient acquire failure.
  // Owner: desktop consumer/watch loop. Canonical suite: app-update-consumer.test.ts.
  it("Should retry acquisition on the next poll without reinstalling a journaled failure", async () => {
    const directory = await mkdtemp(join(tmpdir(), "compozy-update-watch-"));
    const path = join(directory, "operation.json");
    let current = stagedOperation();
    let acquisitions = 0;
    let downloads = 0;
    const errors: Error[] = [];
    const persist = async () => {
      await writeFile(path, JSON.stringify(current));
      return current;
    };
    await persist();
    const consumer = new AppUpdateConsumer({
      currentVersion: "1.0.0",
      transitions: {
        async acquire() {
          acquisitions++;
          if (acquisitions === 1) throw new Error("transient acquire failure");
          current = nextOperation(current);
          return await persist();
        },
        async recover() {
          throw new Error("unexpected recover");
        },
        async renew() {
          return current;
        },
        async phase(transition) {
          current = nextOperation(current, transition.phase, transition.percent);
          return await persist();
        },
        async progress() {
          throw new Error("unexpected progress");
        },
        async verifyArtifact() {
          throw new Error("unexpected verification");
        },
        async fence() {
          throw new Error("unexpected fence");
        },
      },
      installer: {
        async download() {
          downloads++;
          throw new Error("download unavailable");
        },
        async prepareInstall() {
          throw new Error("unexpected preparation");
        },
        async quitAndInstall() {
          throw new Error("unexpected installation");
        },
      },
      onError: error => errors.push(error),
    });
    const watcher = new OperationWatcher({
      path,
      pollIntervalMs: 20,
      onOperation: async operation => await consumer.handle(operation),
      onError: error => errors.push(error),
    });
    try {
      watcher.start();
      await expect.poll(() => current.app?.phase).toBe("failed");
      await expect
        .poll(() => errors.map(error => error.message))
        .toEqual(["transient acquire failure", "download unavailable"]);
      // Further polls must not reinstall the journaled failure.
      await new Promise(resolve => setTimeout(resolve, 80));
      expect(acquisitions).toBe(2);
      expect(downloads).toBe(1);
      expect(errors.map(error => error.message)).toEqual([
        "transient acquire failure",
        "download unavailable",
      ]);
    } finally {
      watcher.stop();
      consumer.stop();
      await rm(directory, { recursive: true, force: true });
    }
  });

  it("Should react to fs.watch updates while avoiding frequent polling when idle", async () => {
    const directory = await mkdtemp(join(tmpdir(), "compozy-operation-watcher-idle-"));
    const path = join(directory, "update-operation.json");
    const observedRevisions: (number | null)[] = [];
    const errors: Error[] = [];
    const watcher = new OperationWatcher({
      path,
      pollIntervalMs: 20,
      idlePollIntervalMs: 60_000,
      onOperation: async operation => {
        observedRevisions.push(operation?.revision ?? null);
        return true;
      },
      onError: error => errors.push(error),
    });
    try {
      watcher.start();
      await expect.poll(() => observedRevisions).toEqual([null]);
      // While idle with fs.watch active, no redundant callbacks fire over 100ms.
      await new Promise(resolve => setTimeout(resolve, 100));
      expect(observedRevisions).toEqual([null]);

      // Writing an operation file delivers immediately via fs.watch despite 60s idle poll.
      const op = stagedOperation();
      await writeFile(path, JSON.stringify(op));
      await expect.poll(() => observedRevisions).toEqual([null, op.revision]);
      expect(errors).toEqual([]);
    } finally {
      watcher.stop();
      await rm(directory, { recursive: true, force: true });
    }
  });

  it("Should report an unreadable operation once and read it again after it changes", async () => {
    const directory = await mkdtemp(join(tmpdir(), "compozy-operation-watcher-unreadable-"));
    const path = join(directory, "update-operation.json");
    const referencePath = join(directory, "reference.json");
    const op = stagedOperation();
    await writeFile(path, JSON.stringify({ ...op, percent: 101 }));
    await writeFile(referencePath, JSON.stringify(op));
    const delivered: (number | null)[] = [];
    const errors: string[] = [];
    let referencePolls = 0;
    const interval = { pollIntervalMs: 20, idlePollIntervalMs: 20 };
    const watcher = new OperationWatcher({
      ...interval,
      path,
      onOperation: async operation => {
        delivered.push(operation?.revision ?? null);
        return true;
      },
      onError: error => errors.push(error.message),
    });
    // This watcher reads its file at each poll, so it counts the polls of the watcher under test.
    const reference = new OperationWatcher({
      ...interval,
      path: referencePath,
      onOperation: async () => {
        referencePolls++;
        return false;
      },
      onError: error => errors.push(error.message),
    });
    try {
      watcher.start();
      await expect.poll(() => errors).toEqual(["The update operation is invalid."]);
      reference.start();
      await expect.poll(() => referencePolls, { timeout: 5_000 }).toBeGreaterThan(4);
      expect(errors).toEqual(["The update operation is invalid."]);
      expect(delivered).toEqual([]);

      const replacement = join(directory, "replacement.json");
      await writeFile(replacement, JSON.stringify(op));
      await rename(replacement, path);
      await expect.poll(() => delivered).toEqual([op.revision]);
      expect(errors).toEqual(["The update operation is invalid."]);
    } finally {
      watcher.stop();
      reference.stop();
      await rm(directory, { recursive: true, force: true });
    }
  });

  it("Should retry at pollIntervalMs instead of idlePollIntervalMs after a transient error", async () => {
    const directory = await mkdtemp(join(tmpdir(), "compozy-operation-watcher-retry-"));
    const path = join(directory, "update-operation.json");
    const op = stagedOperation();
    await writeFile(path, JSON.stringify(op));
    let attempts = 0;
    const delivered: number[] = [];
    const errors: Error[] = [];
    const watcher = new OperationWatcher({
      path,
      pollIntervalMs: 25,
      idlePollIntervalMs: 60_000,
      onOperation: async operation => {
        attempts++;
        if (attempts === 1) {
          throw new Error("transient handler error");
        }
        if (operation) delivered.push(operation.revision);
        return true;
      },
      onError: error => errors.push(error),
    });
    try {
      watcher.start();
      await expect.poll(() => delivered, { timeout: 1_000 }).toEqual([op.revision]);
      expect(attempts).toBe(2);
      expect(errors.map(error => error.message)).toEqual(["transient handler error"]);
    } finally {
      watcher.stop();
      await rm(directory, { recursive: true, force: true });
    }
  });
});
