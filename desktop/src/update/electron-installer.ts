import { basename } from "node:path";
import type { EventEmitter } from "node:events";

import { app, autoUpdater as nativeAutoUpdater } from "electron";
import {
  type AppUpdater,
  autoUpdater,
  CancellationToken,
  type ProgressInfo,
  type UpdateCheckResult,
} from "electron-updater";

import type { AppOperationState } from "./operation-contract";
import {
  isRecordedVersion,
  PackageInstallError,
  recordedUpdateAsset,
} from "./electron-installer-policy";
import { readPackageType } from "../state/app-state";
import { installLinuxPackage, isLinuxPackage, type LinuxPackageType } from "./package-install";
import { recordedReleaseFeed } from "./recorded-release-provider";

export interface DownloadedAppUpdate {
  readonly artifactPath: string;
  readonly version: string;
}

export interface AppUpdateInstaller {
  download(
    operation: AppOperationState,
    onProgress: (percent: number) => Promise<void>,
    signal: AbortSignal
  ): Promise<DownloadedAppUpdate>;
  prepareInstall(signal: AbortSignal): Promise<void>;
  /**
   * Runs a Linux package install before the restart is confirmed, so a refused password prompt
   * leaves the window and its edits open. Other installers install while quitting.
   */
  installPackage?(signal: AbortSignal): Promise<void>;
  quitAndInstall(signal: AbortSignal): Promise<void>;
}

type NativeUpdater = Pick<EventEmitter, "on" | "off"> & { checkForUpdates(): void };

/** Leaves the recorded-release fallback most of the 60-second download inactivity budget. */
const FEED_CHECK_TIMEOUT_MS = 20_000;

interface ElectronUpdateInstallerOptions {
  readonly updater?: AppUpdater;
  readonly nativeUpdater?: NativeUpdater | null;
  readonly prepareForRestart: (signal: AbortSignal) => Promise<void>;
  /** Reports a channel feed failure that the recorded release download replaced. */
  readonly onFeedFallback?: (error: Error) => void;
  /**
   * How the app was installed; deb and pacman install through a privileged package command.
   * Read from electron-builder's `package-type` resource when omitted.
   */
  readonly packageType?: string | undefined;
  readonly runPackageInstall?: typeof installLinuxPackage;
}

export class ElectronUpdateInstaller implements AppUpdateInstaller {
  readonly #updater: AppUpdater;
  readonly #nativeUpdater: NativeUpdater | null;
  readonly #prepareForRestart: (signal: AbortSignal) => Promise<void>;
  readonly #onFeedFallback: (error: Error) => void;
  readonly #packageType: Promise<LinuxPackageType | null>;
  readonly #runPackageInstall: typeof installLinuxPackage;
  #prepared = false;
  #artifactPath: string | null = null;
  /** The recorded sha256 the elevated install checks again on its root-owned copy. */
  #artifactDigest = "";
  #packageInstalled = false;
  #installingPackage = false;
  /** The release the current download belongs to, and the one a package install completed. */
  #release: string | null = null;
  #installedRelease: string | null = null;

  constructor(options: ElectronUpdateInstallerOptions) {
    this.#updater = options.updater ?? autoUpdater;
    this.#nativeUpdater =
      options.nativeUpdater === undefined
        ? process.platform === "darwin"
          ? nativeAutoUpdater
          : null
        : options.nativeUpdater;
    this.#prepareForRestart = options.prepareForRestart;
    this.#onFeedFallback = options.onFeedFallback ?? (() => {});
    const packageType =
      "packageType" in options
        ? Promise.resolve(options.packageType)
        : readPackageType(process.resourcesPath);
    this.#packageType = packageType.then(
      type => (isLinuxPackage(type) ? type : null),
      () => null
    );
    this.#runPackageInstall = options.runPackageInstall ?? installLinuxPackage;
    this.#updater.autoDownload = false;
    this.#updater.autoInstallOnAppQuit = false;
    this.#updater.disableDifferentialDownload = app.runningUnderARM64Translation;
  }

  async download(
    operation: AppOperationState,
    onProgress: (percent: number) => Promise<void>,
    signal: AbortSignal
  ): Promise<DownloadedAppUpdate> {
    signal.throwIfAborted();
    this.#prepared = false;
    this.#artifactPath = null;
    this.#packageInstalled = false;
    this.#release = [operation.to_version, operation.asset, operation.digest].join("\n");
    this.#artifactDigest = operation.digest;
    const { checked, feedError } = await this.#checkRecordedRelease(operation, signal);
    if (!checked?.isUpdateAvailable) {
      throw new Error("The update feed does not match the recorded app release.");
    }
    const recordedAsset = recordedUpdateAsset(checked.updateInfo, operation);

    let progressQueue = Promise.resolve();
    let progressError: unknown;
    const cancellation = new CancellationToken();
    const cancel = () => cancellation.cancel();
    signal.addEventListener("abort", cancel, { once: true });
    const handleProgress = (progress: ProgressInfo): void => {
      if (signal.aborted) return;
      const percent = Math.max(0, Math.min(100, Math.round(progress.percent)));
      progressQueue = progressQueue
        .then(async () => {
          signal.throwIfAborted();
          await onProgress(percent);
        })
        .catch(error => {
          progressError = error;
        });
    };
    this.#updater.on("download-progress", handleProgress);
    // The recorded provider carries only the sha256, so a blockmap differential, verified by
    // sha512, can never pass; it would download changed ranges, fail, then fall back anyway.
    this.#updater.disableDifferentialDownload =
      app.runningUnderARM64Translation || feedError !== null;
    let paths: string[];
    try {
      signal.throwIfAborted();
      paths = await this.#updater.downloadUpdate(cancellation);
      signal.throwIfAborted();
      await progressQueue;
    } catch (error) {
      signal.throwIfAborted();
      // The recorded provider resolves locally, so an unreachable release fails here.
      throw feedError ? bothSourcesFailed(feedError, error) : error;
    } finally {
      signal.removeEventListener("abort", cancel);
      this.#updater.off("download-progress", handleProgress);
    }
    if (progressError) throw progressError;
    const artifactPath = paths.find(path => basename(path) === recordedAsset);
    if (!artifactPath) {
      throw new Error("The downloaded update does not match the recorded app asset.");
    }
    this.#artifactPath = artifactPath;
    return { artifactPath, version: checked.updateInfo.version };
  }

  /**
   * Reads the channel feed, or the recorded release when the feed is unreachable, names another
   * version, or does not list the recorded asset.
   *
   * The channel manifest is served from raw.githubusercontent.com, a host the daemon never
   * contacts and that some networks block. It is also published minutes after the GitHub
   * release the daemon plans from, so right after a release it still names the previous
   * version, and a later release can make it name a newer one. The daemon already reached the
   * recorded GitHub release while planning, so that release is the fallback source for the
   * recorded asset and digest; no other version is ever installed under this operation.
   */
  async #checkRecordedRelease(
    operation: AppOperationState,
    signal: AbortSignal
  ): Promise<{ checked: UpdateCheckResult | null; feedError: Error | null }> {
    let feedError: Error;
    try {
      const checked = await this.#checkChannelFeed();
      signal.throwIfAborted();
      const feedVersion = checked?.updateInfo.version;
      if (feedVersion !== undefined && !isRecordedVersion(feedVersion, operation)) {
        feedError = new Error(
          `The update feed names version ${feedVersion}, not the recorded ${operation.to_version}.`
        );
      } else if (checked && !listsRecordedAsset(checked.updateInfo, operation)) {
        // The Linux channel manifest lists only the AppImage; deb and pacman installs read the
        // recorded release, which carries their package.
        feedError = new Error(`The update feed does not list ${operation.asset.trim()}.`);
      } else {
        return { checked, feedError: null };
      }
    } catch (error) {
      signal.throwIfAborted();
      feedError = asError(error);
    }
    this.#onFeedFallback(feedError);
    try {
      this.#updater.setFeedURL(recordedReleaseFeed(operation));
      const checked = await this.#updater.checkForUpdates();
      signal.throwIfAborted();
      return { checked, feedError };
    } catch (releaseError) {
      signal.throwIfAborted();
      throw bothSourcesFailed(feedError, releaseError);
    } finally {
      // Restores app-update.yml as the feed for the next check; the checked provider stays
      // bound to this download.
      this.#updater.updateConfigPath = null;
    }
  }

  /** Checks the channel feed, failing a stalled request so the fallback can run. */
  async #checkChannelFeed(): Promise<UpdateCheckResult | null> {
    const check = this.#updater.checkForUpdates();
    let timer: NodeJS.Timeout | undefined;
    const expired = new Promise<"expired">(resolve => {
      timer = setTimeout(() => resolve("expired"), FEED_CHECK_TIMEOUT_MS);
      timer.unref();
    });
    try {
      const first = await Promise.race([check, expired]);
      if (first !== "expired") return first;
    } finally {
      clearTimeout(timer);
    }
    // electron-updater cannot cancel one check and hands a pending check to the next caller,
    // so fail the stalled feed request before the fallback checks again.
    await this.#updater.netSession.closeAllConnections();
    try {
      return await check;
    } catch (error) {
      throw new Error("The update feed did not answer in time.", { cause: error });
    }
  }

  async prepareInstall(signal: AbortSignal): Promise<void> {
    signal.throwIfAborted();
    this.#prepared = false;
    this.#packageInstalled = false;
    const nativeUpdater = this.#nativeUpdater;
    if (nativeUpdater) {
      // With autoInstallOnAppQuit disabled, electron-updater only prepares its ZIP proxy.
      // Squirrel must finish staging before any shell resource is closed.
      await new Promise<void>((resolve, reject) => {
        const clear = () => {
          nativeUpdater.off("update-downloaded", ready);
          nativeUpdater.off("error", failed);
          signal.removeEventListener("abort", canceled);
        };
        const ready = () => {
          clear();
          resolve();
        };
        const failed = (error: Error) => {
          clear();
          reject(error);
        };
        const canceled = () => {
          clear();
          reject(signal.reason);
        };
        nativeUpdater.on("update-downloaded", ready);
        nativeUpdater.on("error", failed);
        signal.addEventListener("abort", canceled, { once: true });
        try {
          nativeUpdater.checkForUpdates();
        } catch (error) {
          clear();
          reject(error);
        }
      });
    }
    signal.throwIfAborted();
    this.#prepared = true;
  }

  /**
   * Installs a deb or pacman update through the system password prompt while the shell, its
   * window and its edits are still intact. A refusal throws {@link PackageInstallError} and
   * leaves the app as it was; only a zero exit of the package command marks it installed.
   */
  async installPackage(signal: AbortSignal): Promise<void> {
    signal.throwIfAborted();
    const packageType = await this.#packageType;
    if (!packageType) return;
    if (!this.#prepared || !this.#artifactPath) {
      throw new Error("The app installer is not ready to restart.");
    }
    if (this.#installingPackage) throw new Error("The app package is already installing.");
    if (this.#release !== null && this.#release === this.#installedRelease) {
      // A deferred restart already installed this release; retrying only restarts the app.
      this.#packageInstalled = true;
      return;
    }
    this.#installingPackage = true;
    // Any attempt may change the installed files, so only a completed install can be reused.
    this.#installedRelease = null;
    try {
      // The command's real exit is the outcome, even after the deadline signaled it.
      await this.#runPackageInstall(packageType, this.#artifactPath, this.#artifactDigest, signal);
    } catch (error) {
      throw new PackageInstallError(error);
    } finally {
      this.#installingPackage = false;
    }
    this.#packageInstalled = true;
    this.#installedRelease = this.#release;
  }

  async quitAndInstall(signal: AbortSignal): Promise<void> {
    signal.throwIfAborted();
    if (!this.#prepared) throw new Error("The app installer is not ready to restart.");
    const packageType = await this.#packageType;
    if (packageType && !this.#packageInstalled) {
      throw new Error("The app package is not installed.");
    }
    await this.#prepareForRestart(signal);
    signal.throwIfAborted();
    if (packageType) {
      // The package already replaced the app on disk; the relaunch starts the new version.
      app.relaunch();
      app.quit();
      return;
    }
    this.#updater.quitAndInstall(process.platform === "win32", true);
  }
}

function listsRecordedAsset(
  updateInfo: { readonly files: readonly { readonly url: string }[] },
  operation: AppOperationState
): boolean {
  return updateInfo.files.some(file => basename(file.url) === operation.asset.trim());
}

/** Keeps both causes; the release failure stays last because it ended the update. */
function bothSourcesFailed(feedError: Error, releaseError: unknown): AggregateError {
  return new AggregateError(
    [feedError, releaseError],
    "The update feed was not usable and the recorded app release failed " +
      `(${feedError.message}; ${asError(releaseError).message}).`
  );
}

function asError(error: unknown): Error {
  return error instanceof Error ? error : new Error(String(error));
}
