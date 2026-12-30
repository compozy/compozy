import * as m from "@compozy/i18n/messages/desktop_update";
import { randomUUID } from "node:crypto";

import { decideAppUpdateAction } from "./consumer-policy";
import type { AppUpdateInstaller } from "./electron-installer";
import { PackageInstallError } from "./electron-installer-policy";
import type { UpdateOperation } from "./operation-contract";
import type { TransitionIdentity, UpdateTransitionPort } from "./transition-client";

const APPLY_WATCHDOG_MS = 10 * 60 * 1000;
const DOWNLOAD_IDLE_MS = 60 * 1000;
const INSTALLER_WATCHDOG_MS = 5 * 60 * 1000;
const QUIT_WATCHDOG_MS = 30 * 1000;
const LEASE_RENEWAL_MS = 30 * 1000;
const PROGRESS_REPORT_MS = 5 * 1000;
const PROGRESS_REPORT_POINTS = 5;

export type AppUpdateTransitions = UpdateTransitionPort;

function identity(operation: UpdateOperation, executorGeneration: string): TransitionIdentity {
  return {
    operationId: operation.operation_id,
    revision: operation.revision,
    executorGeneration,
  };
}

export class AppUpdateConsumer {
  readonly #currentVersion: string;
  readonly #transitions: UpdateTransitionPort;
  readonly #installer: AppUpdateInstaller;
  readonly #confirmRestart: (() => Promise<boolean>) | undefined;
  readonly #now: () => Date;
  readonly #onError: (error: Error) => void;
  readonly #executorGeneration = randomUUID();
  #activeOperation = "";
  #deadlineTimer: NodeJS.Timeout | null = null;
  #packageInstall: Promise<void> | null = null;
  #quitting = false;

  constructor(options: {
    currentVersion: string;
    transitions: UpdateTransitionPort;
    installer: AppUpdateInstaller;
    confirmRestart?: () => Promise<boolean>;
    now?: () => Date;
    onError: (error: Error) => void;
  }) {
    this.#currentVersion = options.currentVersion;
    this.#transitions = options.transitions;
    this.#installer = options.installer;
    this.#confirmRestart = options.confirmRestart;
    this.#now = options.now ?? (() => new Date());
    this.#onError = options.onError;
  }

  async handle(operation: UpdateOperation | null): Promise<boolean> {
    this.#clearDeadline();
    if (!operation) return true;
    if (this.#activeOperation === operation.operation_id) return false;
    const decision = decideAppUpdateAction(operation, this.#currentVersion, this.#now());
    if (decision.kind === "wait") {
      this.#scheduleDeadline(operation);
      return true;
    }
    if (decision.kind === "ignore") return true;
    this.#activeOperation = operation.operation_id;
    try {
      switch (decision.kind) {
        case "install":
          await this.#install(operation, false);
          break;
        case "recover-install":
          await this.#install(operation, true);
          break;
        case "verify-restart":
          await this.#verifyRestart(operation);
          break;
        case "fail-silent-install":
          await this.#failInterrupted(operation, decision.reason);
          break;
      }
      return true;
    } catch (error) {
      this.#onError(error instanceof Error ? error : new Error(String(error)));
      return false;
    } finally {
      this.#activeOperation = "";
    }
  }

  stop(): void {
    this.#clearDeadline();
  }

  /** Stops the consumer for a quit, after a running package install settles. */
  async quit(): Promise<void> {
    await this.whenPackageInstallSettled();
    this.stop();
  }

  /**
   * Holds a quit while a package install runs. Once authenticated the command runs as root and
   * outlives the app, so the quit waits for its exit, keeps the lease renewed meanwhile, and
   * resolves after the real outcome is journaled. An install that succeeds during the quit skips
   * the restart; the next launch verifies the installed version.
   */
  async whenPackageInstallSettled(): Promise<void> {
    // A package step that has not started yet never starts after the quit.
    this.#quitting = true;
    const settled = this.#packageInstall;
    if (settled) await settled;
  }

  async #install(operation: UpdateOperation, recover: boolean): Promise<void> {
    const appOperation = operation.app;
    if (!appOperation) return;
    let current = recover
      ? await this.#transitions.recover(identity(operation, this.#executorGeneration))
      : await this.#transitions.acquire(identity(operation, this.#executorGeneration));
    current = await this.#transitions.phase({
      ...identity(current, this.#executorGeneration),
      phase: "applying",
      percent: 0,
      watchdogDeadline: new Date(this.#now().getTime() + APPLY_WATCHDOG_MS),
    });
    let transitionQueue = Promise.resolve();
    const updateCurrent = (run: (value: UpdateOperation) => Promise<UpdateOperation>) => {
      const result = transitionQueue.then(async () => {
        current = await run(current);
        return current;
      });
      transitionQueue = result.then(
        () => undefined,
        () => undefined
      );
      return result;
    };
    const renewal = setInterval(() => {
      void updateCurrent(
        async value => await this.#transitions.renew(identity(value, this.#executorGeneration))
      ).catch(error => this.#onError(error instanceof Error ? error : new Error(String(error))));
    }, LEASE_RENEWAL_MS);
    renewal.unref();
    let packageSettled: (() => void) | null = null;
    try {
      let lastProgress = 0;
      const reportDue = progressReports(() => this.#now().getTime());
      const downloaded = await withInstallerDeadline(
        APPLY_WATCHDOG_MS,
        m.desktop_update_download_timeout({}, { locale: "en" }),
        async (signal, heartbeat) =>
          await this.#installer.download(
            appOperation,
            async percent => {
              signal.throwIfAborted();
              if (percent > lastProgress) {
                lastProgress = percent;
                heartbeat();
              }
              if (!reportDue(percent)) return;
              await updateCurrent(async value => {
                signal.throwIfAborted();
                return await this.#transitions.progress(
                  identity(value, this.#executorGeneration),
                  percent
                );
              });
            },
            signal
          ),
        DOWNLOAD_IDLE_MS
      );
      if (
        downloaded.version.trim().replace(/^v/, "") !==
        appOperation.to_version.trim().replace(/^v/, "")
      ) {
        throw new Error("The downloaded app version does not match the update operation.");
      }
      await transitionQueue;
      current = await updateCurrent(
        async value =>
          await this.#transitions.verifyArtifact(
            identity(value, this.#executorGeneration),
            appOperation.attempt_id,
            downloaded.artifactPath
          )
      );
      current = await updateCurrent(
        async value =>
          await this.#transitions.phase({
            ...identity(value, this.#executorGeneration),
            phase: "installer-handoff",
            percent: 100,
            watchdogDeadline: new Date(this.#now().getTime() + INSTALLER_WATCHDOG_MS),
          })
      );
      await withInstallerDeadline(
        INSTALLER_WATCHDOG_MS,
        m.desktop_update_installer_timeout({}, { locale: "en" }),
        async signal => await this.#installer.prepareInstall(signal)
      );
      // A deb or pacman package installs through the system password prompt before the restart
      // is confirmed: the window and its edits stay open if the prompt is refused, and the lease
      // keeps renewing while it is open. The deadline signals the command but waits for its exit:
      // once authenticated it runs as root, and only its real outcome is journaled. A later
      // deferral keeps the installed package for the next launch.
      if (this.#installer.installPackage && this.#quitting) {
        // The shell is quitting: no password prompt without a window and no unsupervised root
        // command. The quit is not an installer failure, so it consumes none of the budget.
        clearInterval(renewal);
        await transitionQueue;
        await this.#transitions.phase({
          ...identity(current, this.#executorGeneration),
          phase: "failed",
          percent: -1,
          lastError: m.desktop_update_previous_install_incomplete({}, { locale: "en" }),
          outcome: "failed",
          watchdogDeadline: "clear",
        });
        return;
      }
      if (this.#installer.installPackage) {
        const settled = Promise.withResolvers<void>();
        packageSettled = () => {
          this.#packageInstall = null;
          settled.resolve();
        };
        this.#packageInstall = settled.promise;
      }
      await withInstallerDeadline(
        INSTALLER_WATCHDOG_MS,
        m.desktop_update_installer_timeout({}, { locale: "en" }),
        async signal => await this.#installer.installPackage?.(signal),
        undefined,
        "wait-for-exit"
      );
      if (this.#quitting) {
        // The shell is quitting: the installed package starts on the next launch, which verifies
        // the operation. The lease stays until the renewals in flight settle.
        clearInterval(renewal);
        await transitionQueue;
        return;
      }
      packageSettled?.();
      // Keep the lease while the operator decides. Only the installer runs under the quit deadline.
      if (this.#confirmRestart) {
        await updateCurrent(
          async value => await this.#transitions.fence(identity(value, this.#executorGeneration))
        );
      }
      const restart = (await this.#confirmRestart?.()) ?? true;
      clearInterval(renewal);
      await transitionQueue;
      if (!restart) {
        // The journal permits only restarted or failed after handoff. A deferral can retry
        // immediately and consumes none of the consecutive installer failure budget.
        await this.#transitions.phase({
          ...identity(current, this.#executorGeneration),
          phase: "failed",
          percent: -1,
          lastError: m.desktop_update_restart_deferred({}, { locale: "en" }),
          outcome: "failed",
          watchdogDeadline: "clear",
        });
        return;
      }
      if (this.#confirmRestart) {
        // The operation watcher reads the journal again before Electron exits.
        // Persist a full restart window after the operator accepts.
        current = await this.#transitions.renew(
          identity(current, this.#executorGeneration),
          new Date(this.#now().getTime() + INSTALLER_WATCHDOG_MS)
        );
      }
      await this.#transitions.fence(identity(current, this.#executorGeneration));
      await withInstallerDeadline(
        QUIT_WATCHDOG_MS,
        m.desktop_update_restart_failed({}, { locale: "en" }),
        async signal => await this.#installer.quitAndInstall(signal)
      );
      this.#scheduleDeadline(current);
    } catch (error) {
      clearInterval(renewal);
      await transitionQueue;
      await this.#recordInstallFailure(current, error);
      this.#onError(error instanceof Error ? error : new Error(String(error)));
    } finally {
      clearInterval(renewal);
      // A quit waiting on the package install resumes only after its outcome was journaled.
      packageSettled?.();
    }
  }

  async #recordInstallFailure(operation: UpdateOperation, cause: unknown): Promise<void> {
    const fail = async (value: UpdateOperation) =>
      await this.#transitions.phase({
        ...identity(value, this.#executorGeneration),
        phase: "failed",
        percent: -1,
        lastError: installFailureMessage(cause),
        outcome: "failed",
        watchdogDeadline: "clear",
        incrementFailures: true,
      });
    try {
      await fail(operation);
    } catch (transitionError) {
      // The lease can lapse while an installer waits on the operator. Take the operation back
      // so the attempt is still journaled and leaves the installer handoff.
      try {
        await fail(await this.#transitions.recover(identity(operation, this.#executorGeneration)));
      } catch (recoveryError) {
        throw new AggregateError(
          [cause, transitionError, recoveryError],
          "The app update failed and its outcome could not be journaled."
        );
      }
    }
  }

  async #verifyRestart(operation: UpdateOperation): Promise<void> {
    let current = await this.#transitions.recover(identity(operation, this.#executorGeneration));
    current = await this.#transitions.phase({
      ...identity(current, this.#executorGeneration),
      phase: "restarted",
      percent: 100,
      watchdogDeadline: "clear",
    });
    await this.#transitions.phase({
      ...identity(current, this.#executorGeneration),
      phase: "verified",
      percent: 100,
      outcome: "updated",
      resetFailures: true,
    });
  }

  async #failInterrupted(operation: UpdateOperation, reason: string): Promise<void> {
    const current = await this.#transitions.recover(identity(operation, this.#executorGeneration));
    await this.#transitions.phase({
      ...identity(current, this.#executorGeneration),
      phase: "failed",
      percent: -1,
      lastError: reason,
      outcome: "failed",
      watchdogDeadline: "clear",
      incrementFailures: true,
    });
  }

  #scheduleDeadline(operation: UpdateOperation): void {
    const deadline =
      operation.app?.watchdog_deadline ??
      (operation.app?.phase === "staged" ? operation.holder?.lease_expires_at : undefined);
    if (!deadline) return;
    const delay = Math.max(0, Date.parse(deadline) - this.#now().getTime() + 25);
    this.#deadlineTimer = setTimeout(() => void this.handle(operation), delay);
    this.#deadlineTimer.unref();
  }

  #clearDeadline(): void {
    if (this.#deadlineTimer) clearTimeout(this.#deadlineTimer);
    this.#deadlineTimer = null;
  }
}

/**
 * Decides which progress events go to the journal, because each report starts a process.
 * The "applying" phase already reported 0. The end of the download is always reported.
 */
function progressReports(now: () => number): (percent: number) => boolean {
  let reported = 0;
  let reportedAt = now();
  return percent => {
    if (percent === reported) return false;
    const at = now();
    const due =
      percent === 100 ||
      Math.abs(percent - reported) >= PROGRESS_REPORT_POINTS ||
      at - reportedAt >= PROGRESS_REPORT_MS;
    if (!due) return false;
    reported = percent;
    reportedAt = at;
    return true;
  };
}

class InstallerDeadlineError extends Error {}

/** The update journal always uses the English catalog, even when the shell uses another language. */
function installFailureMessage(cause: unknown): string {
  if (cause instanceof InstallerDeadlineError) return cause.message;
  if (cause instanceof PackageInstallError) {
    return m.desktop_update_package_install_failed({ error: cause.message }, { locale: "en" });
  }
  const networkError = findNetworkError(cause, 0);
  if (networkError) {
    return m.desktop_update_network_failed({ error: networkError }, { locale: "en" });
  }
  return m.desktop_update_install_failed({}, { locale: "en" });
}

function findNetworkError(error: unknown, depth: number): string | undefined {
  if (!(error instanceof Error) || depth > 4) return undefined;
  // An aggregate lists the failures it fell back from first; its last error ended the update.
  if (error instanceof AggregateError) return findNetworkError(error.errors.at(-1), depth + 1);
  const code = /\bnet::ERR_[A-Z0-9_]+\b/u.exec(error.message)?.[0];
  return code ?? findNetworkError(error.cause, depth + 1);
}

async function withInstallerDeadline<T>(
  duration: number,
  message: string,
  run: (signal: AbortSignal, heartbeat: () => void) => Promise<T>,
  inactivityDuration?: number,
  settle: "at-deadline" | "wait-for-exit" = "at-deadline"
): Promise<T> {
  const controller = new AbortController();
  const expired = new Promise<never>((_resolve, reject) => {
    controller.signal.addEventListener("abort", () => reject(controller.signal.reason), {
      once: true,
    });
  });
  const expire = () => controller.abort(new InstallerDeadlineError(message));
  const timer = setTimeout(expire, duration);
  const inactivityTimer = inactivityDuration ? setTimeout(expire, inactivityDuration) : null;
  timer.unref();
  inactivityTimer?.unref();
  const running = run(controller.signal, () => {
    if (!controller.signal.aborted) inactivityTimer?.refresh();
  });
  try {
    if (settle === "wait-for-exit") {
      expired.catch(() => {});
      return await running;
    }
    return await Promise.race([running, expired]);
  } finally {
    clearTimeout(timer);
    if (inactivityTimer) clearTimeout(inactivityTimer);
  }
}
