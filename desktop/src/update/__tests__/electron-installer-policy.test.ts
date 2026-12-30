import { EventEmitter } from "node:events";

import { describe, expect, it, vi } from "vitest";
import type {
  AppUpdater,
  CancellationToken,
  ResolvedUpdateFileInfo,
  UpdateCheckResult,
} from "electron-updater";
import type { ProviderRuntimeOptions } from "electron-updater/out/providers/Provider";

import { ElectronUpdateInstaller } from "../electron-installer";
import { PackageInstallError, recordedUpdateAsset } from "../electron-installer-policy";
import type { AppOperationState } from "../operation-contract";
import type { RecordedReleaseFeed } from "../recorded-release-provider";

const architecture = vi.hoisted(() => ({ translated: false }));
const electronApp = vi.hoisted(() => ({ quit: vi.fn(), relaunch: vi.fn() }));
vi.mock("electron", () => ({
  autoUpdater: {},
  app: {
    get runningUnderARM64Translation() {
      return architecture.translated;
    },
    quit: electronApp.quit,
    relaunch: electronApp.relaunch,
  },
}));
vi.mock("electron-updater", async () => {
  const { CancellationToken } = await import("electron-updater/out/types");
  const { Provider } = await import("electron-updater/out/providers/Provider");
  return { autoUpdater: {}, CancellationToken, Provider };
});

const operation: AppOperationState = {
  from_version: "1.0.0",
  to_version: "1.1.0",
  release_tag: "v1.1.0",
  asset: "CompozyOS-1.1.0-arm64.zip",
  digest: "sha256:abc",
  attempt_id: "attempt-1",
  phase: "staged",
  consecutive_failures: 0,
};

/**
 * How each source answers: the channel feed fails, stalls or names a version; the recorded
 * release download can fail, or serve a payload whose sha256 electron-updater compares with
 * the expected `sha2`.
 */
interface FeedAnswers {
  readonly channel: Error | "stall" | { readonly version: string };
  readonly release?: Error;
  readonly payloadSha256?: string;
}

/** Stands in for electron-updater's feed selection: app-update.yml unless setFeedURL overrides it. */
class FeedUpdater extends EventEmitter {
  feed: RecordedReleaseFeed | null = null;
  disableDifferentialDownload = false;
  resolved: ResolvedUpdateFileInfo[] = [];
  #checkedRelease = false;
  #failStalledCheck: ((error: Error) => void) | null = null;
  readonly #failures: FeedAnswers;
  readonly #files: readonly string[];
  readonly netSession = {
    closeAllConnections: async () => this.#failStalledCheck?.(new Error("net::ERR_ABORTED")),
  };

  constructor(failures: FeedAnswers, files: readonly string[]) {
    super();
    this.#failures = failures;
    this.#files = files;
  }

  set updateConfigPath(_path: string | null) {
    this.feed = null;
  }

  setFeedURL(feed: RecordedReleaseFeed): void {
    this.feed = feed;
  }

  async checkForUpdates(): Promise<UpdateCheckResult> {
    if (!this.feed) {
      const channel = this.#failures.channel;
      if (channel instanceof Error) throw channel;
      if (channel !== "stall") {
        // electron-updater reports no update for a feed that is not newer than the running app.
        const files = [{ url: `CompozyOS-${channel.version}-arm64.zip` }];
        const updateInfo = { version: channel.version, files };
        return {
          isUpdateAvailable: channel.version !== "1.0.0",
          updateInfo,
          versionInfo: updateInfo,
        } as unknown as UpdateCheckResult;
      }
      return await new Promise<never>((_resolve, reject) => {
        this.#failStalledCheck = reject;
      });
    }
    this.#checkedRelease = true;
    const runtime: ProviderRuntimeOptions = {
      isUseMultipleRangeRequest: false,
      platform: "darwin",
      executor: {} as ProviderRuntimeOptions["executor"],
    };
    const provider = new this.feed.updateProvider({}, this, runtime);
    const updateInfo = await provider.getLatestVersion();
    this.resolved = provider.resolveFiles(updateInfo);
    return { isUpdateAvailable: true, updateInfo, versionInfo: updateInfo };
  }

  async downloadUpdate(): Promise<string[]> {
    // The recorded provider resolves locally; its release host is first contacted here.
    if (this.#checkedRelease && this.#failures.release) throw this.#failures.release;
    const payload = this.#failures.payloadSha256;
    const expected = (this.resolved[0]?.info as { sha2?: string } | undefined)?.sha2;
    if (this.#checkedRelease && payload !== undefined && payload !== expected) {
      throw new Error(`sha256 checksum mismatch, expected ${expected}, got ${payload}`);
    }
    return [...this.#files];
  }
}

// Invariant: installer feed identity must exactly match the durable app operation.
describe("electron installer feed policy", () => {
  // Invariant: a Rosetta-to-native update never applies an x64 differential to an arm64 artifact.
  // Owner: Electron installer adapter. Canonical suite: electron-installer-policy.test.ts.
  it.each([true, false])("Should use Electron's Rosetta detection (%s)", translated => {
    architecture.translated = translated;
    try {
      const updater = {} as AppUpdater;
      new ElectronUpdateInstaller({
        updater,
        nativeUpdater: null,
        prepareForRestart: async () => {},
      });
      expect(updater.disableDifferentialDownload).toBe(translated);
    } finally {
      architecture.translated = false;
    }
  });

  it("Should accept the recorded version and asset", () => {
    expect(
      recordedUpdateAsset({ version: "v1.1.0", files: [{ url: operation.asset }] }, operation)
    ).toBe(operation.asset);
  });

  it("Should reject a different version or asset", () => {
    expect(() =>
      recordedUpdateAsset({ version: "1.2.0", files: [{ url: operation.asset }] }, operation)
    ).toThrow("does not match the recorded app release");
    expect(() =>
      recordedUpdateAsset({ version: "1.1.0", files: [{ url: "other.zip" }] }, operation)
    ).toThrow("does not contain the recorded app asset");
  });

  // Invariant: Squirrel has staged a verified payload before the shell prepares to quit.
  // Owner: Electron installer adapter. Canonical suite: electron-installer-policy.test.ts.
  it("Should keep the shell open until the native updater is ready", async () => {
    const nativeUpdater = Object.assign(new EventEmitter(), { checkForUpdates: vi.fn() });
    const prepareForRestart = vi.fn(async () => {});
    const quitAndInstall = vi.fn();
    const updater = Object.assign(new EventEmitter(), { quitAndInstall }) as unknown as AppUpdater;
    const installer = new ElectronUpdateInstaller({ updater, nativeUpdater, prepareForRestart });
    const signal = new AbortController().signal;
    const preparing = installer.prepareInstall(signal);
    expect(nativeUpdater.checkForUpdates).toHaveBeenCalledOnce();
    expect(prepareForRestart).not.toHaveBeenCalled();
    expect(quitAndInstall).not.toHaveBeenCalled();
    nativeUpdater.emit("update-downloaded");
    await preparing;
    await installer.quitAndInstall(signal);
    expect(prepareForRestart).toHaveBeenCalledOnce();
    expect(quitAndInstall).toHaveBeenCalledOnce();
  });

  it.each(["error", "abort"] as const)(
    "Should preserve the shell and ignore late native readiness after %s",
    async cause => {
      const nativeUpdater = Object.assign(new EventEmitter(), { checkForUpdates: vi.fn() });
      const prepareForRestart = vi.fn(async () => {});
      const quitAndInstall = vi.fn();
      const updater = Object.assign(new EventEmitter(), {
        quitAndInstall,
      }) as unknown as AppUpdater;
      const installer = new ElectronUpdateInstaller({ updater, nativeUpdater, prepareForRestart });
      const controller = new AbortController();
      const preparing = installer.prepareInstall(controller.signal);
      const rejected = expect(preparing).rejects.toThrow("native staging failed");
      if (cause === "error") nativeUpdater.emit("error", new Error("native staging failed"));
      else controller.abort(new Error("native staging failed"));
      await rejected;
      nativeUpdater.emit("update-downloaded");
      expect(prepareForRestart).not.toHaveBeenCalled();
      expect(quitAndInstall).not.toHaveBeenCalled();
      expect(nativeUpdater.listenerCount("update-downloaded")).toBe(0);
    }
  );

  // Invariant: a refused deb/pacman install never tears the shell down, journals the command's
  // error without host paths, counts only a zero exit as installed, and can be retried.
  // Owner: Electron installer adapter. Canonical suite: electron-installer-policy.test.ts.
  it.each([
    [
      "a dismissed pkexec prompt",
      "Command pkexec dpkg exited with code 126: Error executing command as another user: Request dismissed",
      "Command pkexec dpkg exited with code 126: Error executing command as another user: Request dismissed",
    ],
    [
      "pkexec without a polkit agent",
      "Command pkexec dpkg exited with code 127: Error executing command as another user: No authentication agent found.",
      "Command pkexec dpkg exited with code 127: Error executing command as another user: No authentication agent found.",
    ],
    [
      "sudo without a password prompt",
      "Command sudo dpkg exited with code 1: sudo: a password is required",
      "Command sudo dpkg exited with code 1: sudo: a password is required",
    ],
    [
      "a package that does not install",
      "Command pkexec dpkg exited with code 1: dpkg: error processing archive /home/ana/.cache/compozyos-updater/pending/CompozyOS-1.1.0-arm64.zip (--install):",
      "Command pkexec dpkg exited with code 1: dpkg: error processing archive CompozyOS-1.1.0-arm64.zip (--install):",
    ],
  ])("Should keep the app running after %s", async (_case, reason, journaled) => {
    electronApp.quit.mockClear();
    electronApp.relaunch.mockClear();
    const artifact = `/tmp/${operation.asset}`;
    const updater = Object.assign(new FeedUpdater({ channel: { version: "1.1.0" } }, [artifact]), {
      quitAndInstall: vi.fn(),
    });
    const prepareForRestart = vi.fn(async () => {});
    const runPackageInstall = vi
      .fn<(type: string, path: string, digest: string, signal: AbortSignal) => Promise<void>>()
      .mockRejectedValueOnce(new Error(reason))
      .mockResolvedValueOnce(undefined);
    const installer = new ElectronUpdateInstaller({
      updater: updater as unknown as AppUpdater,
      nativeUpdater: null,
      prepareForRestart,
      packageType: "deb",
      runPackageInstall,
    });
    const signal = new AbortController().signal;
    await installer.download(operation, async () => {}, signal);
    await installer.prepareInstall(signal);

    const failed = installer.installPackage(signal);
    await expect(failed).rejects.toBeInstanceOf(PackageInstallError);
    await expect(failed).rejects.toThrow(journaled);
    // The elevated install checks the recorded digest again on its own copy.
    expect(runPackageInstall).toHaveBeenLastCalledWith("deb", artifact, operation.digest, signal);
    await expect(installer.quitAndInstall(signal)).rejects.toThrow("not installed");
    expect(prepareForRestart).not.toHaveBeenCalled();
    expect(electronApp.quit).not.toHaveBeenCalled();

    await installer.installPackage(signal);
    await installer.quitAndInstall(signal);
    expect(runPackageInstall).toHaveBeenCalledTimes(2);
    expect(prepareForRestart).toHaveBeenCalledOnce();
    expect(electronApp.relaunch).toHaveBeenCalledOnce();
    expect(electronApp.quit).toHaveBeenCalledOnce();
    // electron-updater's synchronous install, with its silent retry guard and apt-get fallback,
    // never runs for a package install.
    expect(updater.quitAndInstall).not.toHaveBeenCalled();
  });

  // Invariant: after a deferred restart, retrying the release this process already installed only
  // restarts the app; another release still runs the package command.
  // Owner: Electron installer adapter. Canonical suite: electron-installer-policy.test.ts.
  it("Should not install the same package twice after a deferred restart", async () => {
    electronApp.quit.mockClear();
    const next = {
      ...operation,
      to_version: "1.2.0",
      release_tag: "v1.2.0",
      asset: "CompozyOS-1.2.0-arm64.zip",
      // The feed still names 1.1.0, so 1.2.0 comes from the recorded release and its sha256.
      digest: `sha256:${"cd".repeat(32)}`,
    };
    const updater = new FeedUpdater({ channel: { version: "1.1.0" } }, [
      `/tmp/${operation.asset}`,
      `/tmp/${next.asset}`,
    ]);
    const prepareForRestart = vi.fn(async () => {});
    const runPackageInstall = vi.fn(async () => {});
    const installer = new ElectronUpdateInstaller({
      updater: updater as unknown as AppUpdater,
      nativeUpdater: null,
      prepareForRestart,
      packageType: "deb",
      runPackageInstall,
    });
    const signal = new AbortController().signal;
    const attempt = async (recorded: AppOperationState) => {
      await installer.download(recorded, async () => {}, signal);
      await installer.prepareInstall(signal);
      await installer.installPackage(signal);
    };

    // Installed, then the operator chose Stay: no restart.
    await attempt(operation);
    expect(runPackageInstall).toHaveBeenCalledTimes(1);
    // Retry of the same release: no second password prompt, and the restart proceeds.
    await attempt(operation);
    expect(runPackageInstall).toHaveBeenCalledTimes(1);
    await installer.quitAndInstall(signal);
    expect(prepareForRestart).toHaveBeenCalledOnce();
    expect(electronApp.quit).toHaveBeenCalledOnce();
    // A different release installs normally.
    await attempt(next);
    expect(runPackageInstall).toHaveBeenCalledTimes(2);
    expect(runPackageInstall).toHaveBeenLastCalledWith(
      "deb",
      `/tmp/${next.asset}`,
      next.digest,
      signal
    );
  });

  // Invariant: a failed install of another release voids the cached one, because the attempt may
  // have changed the installed files.
  // Owner: Electron installer adapter. Canonical suite: electron-installer-policy.test.ts.
  it("Should install a release again after another release failed to install", async () => {
    const other = {
      ...operation,
      to_version: "1.2.0",
      release_tag: "v1.2.0",
      asset: "CompozyOS-1.2.0-arm64.zip",
      digest: `sha256:${"cd".repeat(32)}`,
    };
    const updater = new FeedUpdater({ channel: { version: "1.1.0" } }, [
      `/tmp/${operation.asset}`,
      `/tmp/${other.asset}`,
    ]);
    const runPackageInstall = vi
      .fn<(type: string, path: string, digest: string, signal: AbortSignal) => Promise<void>>()
      .mockResolvedValueOnce(undefined)
      .mockRejectedValueOnce(new Error("Command pkexec dpkg exited with code 1"))
      .mockResolvedValueOnce(undefined);
    const installer = new ElectronUpdateInstaller({
      updater: updater as unknown as AppUpdater,
      nativeUpdater: null,
      prepareForRestart: async () => {},
      packageType: "deb",
      runPackageInstall,
    });
    const signal = new AbortController().signal;
    const attempt = async (recorded: AppOperationState) => {
      await installer.download(recorded, async () => {}, signal);
      await installer.prepareInstall(signal);
      await installer.installPackage(signal);
    };

    await attempt(operation);
    await expect(attempt(other)).rejects.toBeInstanceOf(PackageInstallError);
    await attempt(operation);
    expect(runPackageInstall).toHaveBeenCalledTimes(3);
    expect(runPackageInstall).toHaveBeenLastCalledWith(
      "deb",
      `/tmp/${operation.asset}`,
      operation.digest,
      signal
    );
  });

  it("Should refuse to install a package before a verified download", async () => {
    const runPackageInstall = vi.fn(async () => {});
    const installer = new ElectronUpdateInstaller({
      updater: Object.assign(new EventEmitter(), {
        quitAndInstall: vi.fn(),
      }) as unknown as AppUpdater,
      nativeUpdater: null,
      prepareForRestart: async () => {},
      packageType: "pacman",
      runPackageInstall,
    });
    const signal = new AbortController().signal;
    await installer.prepareInstall(signal);
    await expect(installer.installPackage(signal)).rejects.toThrow("not ready");
    expect(runPackageInstall).not.toHaveBeenCalled();
  });

  it("Should install AppImage updates only while quitting", async () => {
    const prepareForRestart = vi.fn(async () => {});
    const quitAndInstall = vi.fn();
    const updater = Object.assign(new EventEmitter(), { quitAndInstall }) as unknown as AppUpdater;
    const installer = new ElectronUpdateInstaller({
      updater,
      nativeUpdater: null,
      prepareForRestart,
      packageType: "appimage",
    });
    const signal = new AbortController().signal;
    await installer.prepareInstall(signal);
    await installer.installPackage(signal);
    expect(quitAndInstall).not.toHaveBeenCalled();
    await installer.quitAndInstall(signal);
    expect(prepareForRestart).toHaveBeenCalledOnce();
    expect(quitAndInstall).toHaveBeenCalledOnce();
  });

  it("Should cancel the download and refuse completion after its deadline", async () => {
    let token: CancellationToken | undefined;
    let finish!: () => void;
    const blocked = new Promise<void>(resolve => {
      finish = resolve;
    });
    const updater = Object.assign(new EventEmitter(), {
      checkForUpdates: async () => ({
        isUpdateAvailable: true,
        updateInfo: { version: "1.1.0", files: [{ url: operation.asset }] },
      }),
      downloadUpdate: async (cancellation: CancellationToken) => {
        token = cancellation;
        await blocked;
        return [`/tmp/${operation.asset}`];
      },
    }) as unknown as AppUpdater;
    const installer = new ElectronUpdateInstaller({
      updater,
      nativeUpdater: null,
      prepareForRestart: async () => {},
    });
    const controller = new AbortController();
    const downloading = installer.download(operation, async () => {}, controller.signal);
    await vi.waitFor(() => expect(token).toBeDefined());
    // The channel feed carries sha512 blockmaps, so native downloads keep the differential.
    expect(updater.disableDifferentialDownload).toBe(false);
    controller.abort(new Error("download deadline exceeded"));
    expect(token?.cancelled).toBe(true);
    finish();
    await expect(downloading).rejects.toThrow("download deadline exceeded");
  });

  // Invariant: an unreachable channel feed host cannot block the release the daemon recorded,
  // and the recorded download is verified against the daemon's signed sha256.
  // Owner: Electron installer adapter. Canonical suite: electron-installer-policy.test.ts.
  const feeds = [
    { feed: "closes the connection", channel: new Error("net::ERR_CONNECTION_CLOSED") },
    { feed: "never answers", channel: "stall" as const },
  ];
  it.each(feeds)("Should download the recorded release if the feed $feed", async ({ channel }) => {
    vi.useFakeTimers();
    const sha256 = "ab".repeat(32);
    const recorded = { ...operation, digest: `sha256:${sha256}` };
    const updater = new FeedUpdater({ channel }, [`/tmp/${recorded.asset}`]);
    const feedFailures: Error[] = [];
    const installer = new ElectronUpdateInstaller({
      updater: updater as unknown as AppUpdater,
      nativeUpdater: null,
      prepareForRestart: async () => {},
      onFeedFallback: error => feedFailures.push(error),
    });

    try {
      const signal = new AbortController().signal;
      const downloading = installer.download(recorded, async () => {}, signal);
      // A stalled feed check fails after its 20-second budget, inside the download deadline.
      await vi.advanceTimersByTimeAsync(20_000);
      await expect(downloading).resolves.toEqual({
        artifactPath: `/tmp/${recorded.asset}`,
        version: "1.1.0",
      });
    } finally {
      vi.useRealTimers();
    }
    const reported =
      channel === "stall" ? "The update feed did not answer in time." : channel.message;
    expect(feedFailures.map(error => error.message)).toEqual([reported]);
    expect(updater.resolved.map(file => ({ url: file.url.href, info: file.info }))).toEqual([
      {
        url: "https://github.com/compozy/compozy/releases/download/v1.1.0/CompozyOS-1.1.0-arm64.zip",
        info: { url: recorded.asset, sha2: sha256 },
      },
    ]);
    // The next attempt reads the channel feed again.
    expect(updater.feed).toBeNull();
    // The sha256-only recorded download never tries a sha512 blockmap differential.
    expect(updater.disableDifferentialDownload).toBe(true);
  });

  it("Should report both sources when the recorded release download fails too", async () => {
    const updater = new FeedUpdater(
      {
        channel: new Error("net::ERR_CONNECTION_CLOSED"),
        release: new Error("net::ERR_NAME_NOT_RESOLVED"),
      },
      []
    );
    const installer = new ElectronUpdateInstaller({
      updater: updater as unknown as AppUpdater,
      nativeUpdater: null,
      prepareForRestart: async () => {},
    });

    await expect(
      installer.download(
        { ...operation, digest: `sha256:${"cd".repeat(32)}` },
        async () => {},
        new AbortController().signal
      )
    ).rejects.toThrow(
      "The update feed was not usable and the recorded app release failed " +
        "(net::ERR_CONNECTION_CLOSED; net::ERR_NAME_NOT_RESOLVED)."
    );
    expect(updater.feed).toBeNull();
  });

  // Invariant: a reachable channel feed that names another version never blocks or replaces the
  // recorded release; the installed version is always the recorded one, verified against the
  // daemon's signed sha256.
  // Owner: Electron installer adapter. Canonical suite: electron-installer-policy.test.ts.
  it.each([
    { feed: "still names the previous release", version: "1.0.0" },
    { feed: "already names a newer release", version: "1.2.0" },
  ])("Should install the recorded release when the feed $feed", async ({ version }) => {
    const sha256 = "ef".repeat(32);
    const recorded = { ...operation, digest: `sha256:${sha256}` };
    const updater = new FeedUpdater({ channel: { version }, payloadSha256: sha256 }, [
      `/tmp/${recorded.asset}`,
    ]);
    const feedFailures: Error[] = [];
    const installer = new ElectronUpdateInstaller({
      updater: updater as unknown as AppUpdater,
      nativeUpdater: null,
      prepareForRestart: async () => {},
      onFeedFallback: error => feedFailures.push(error),
    });

    await expect(
      installer.download(recorded, async () => {}, new AbortController().signal)
    ).resolves.toEqual({ artifactPath: `/tmp/${recorded.asset}`, version: "1.1.0" });
    expect(feedFailures.map(error => error.message)).toEqual([
      `The update feed names version ${version}, not the recorded 1.1.0.`,
    ]);
    expect(updater.resolved.map(file => ({ url: file.url.href, info: file.info }))).toEqual([
      {
        url: "https://github.com/compozy/compozy/releases/download/v1.1.0/CompozyOS-1.1.0-arm64.zip",
        info: { url: recorded.asset, sha2: sha256 },
      },
    ]);
    expect(updater.feed).toBeNull();
    // The sha256-only recorded download never tries a sha512 blockmap differential.
    expect(updater.disableDifferentialDownload).toBe(true);
  });

  // Invariant: a deb or pacman install reads its package from the recorded release when the
  // channel feed names the recorded version but lists only another format (the AppImage).
  // Owner: Electron installer adapter. Canonical suite: electron-installer-policy.test.ts.
  it("Should install the recorded package when the current feed does not list it", async () => {
    const sha256 = "aa".repeat(32);
    const recorded = {
      ...operation,
      asset: "CompozyOS-1.1.0-linux-x64.deb",
      digest: `sha256:${sha256}`,
    };
    const updater = new FeedUpdater({ channel: { version: "1.1.0" }, payloadSha256: sha256 }, [
      `/tmp/${recorded.asset}`,
    ]);
    const feedFailures: Error[] = [];
    const installer = new ElectronUpdateInstaller({
      updater: updater as unknown as AppUpdater,
      nativeUpdater: null,
      prepareForRestart: async () => {},
      onFeedFallback: error => feedFailures.push(error),
      packageType: "deb",
    });

    await expect(
      installer.download(recorded, async () => {}, new AbortController().signal)
    ).resolves.toEqual({ artifactPath: `/tmp/${recorded.asset}`, version: "1.1.0" });
    expect(feedFailures.map(error => error.message)).toEqual([
      "The update feed does not list CompozyOS-1.1.0-linux-x64.deb.",
    ]);
    expect(updater.resolved.map(file => file.url.href)).toEqual([
      "https://github.com/compozy/compozy/releases/download/v1.1.0/CompozyOS-1.1.0-linux-x64.deb",
    ]);
  });

  it("Should fail the stale-feed fallback when the release payload digest differs", async () => {
    const recorded = { ...operation, digest: `sha256:${"ef".repeat(32)}` };
    const updater = new FeedUpdater(
      { channel: { version: "1.0.0" }, payloadSha256: "00".repeat(32) },
      [`/tmp/${recorded.asset}`]
    );
    const installer = new ElectronUpdateInstaller({
      updater: updater as unknown as AppUpdater,
      nativeUpdater: null,
      prepareForRestart: async () => {},
    });

    await expect(
      installer.download(recorded, async () => {}, new AbortController().signal)
    ).rejects.toThrow("checksum mismatch");
    expect(updater.feed).toBeNull();
  });
});
