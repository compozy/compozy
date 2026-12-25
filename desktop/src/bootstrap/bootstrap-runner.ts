import * as m from "@compozy/i18n/messages/desktop_boot";
import { DesktopBootError } from "../boot/desktop-failure";
import { spawn } from "node:child_process";
import { homedir } from "node:os";
import { dirname, resolve } from "node:path";
import { createInterface } from "node:readline";

import {
  bootstrapLogRecord,
  parseBootstrapEvent,
  type BootstrapEvent,
  type BootstrapResolution,
} from "./bootstrap-event";
import { verifyRuntimeBundle } from "./bundle-integrity";
import { appendLogLine } from "../files/log-file";
import { ensurePrivateDirectory } from "../files/private-directory";
import type { DesktopBuildChannel } from "../release/build-channel";

const MAXIMUM_STDERR_BYTES = 64 * 1024;
/** A line of the runtime's own text log. It reports work, not the reason that ended the process. */
const RUNTIME_LOG_LINE = /^time=\S+ level=\S+ /u;

export type BootstrapResult = NonNullable<BootstrapEvent["daemon"]> & {
  readonly resolution: BootstrapResolution;
};

export class BootstrapRunner {
  readonly #bundlePath: string;
  readonly #manifestPath: string;
  readonly #logPath: string;
  readonly #minimumRuntime: string;
  readonly #appVersion: string;
  readonly #channel: DesktopBuildChannel;
  readonly #bootId: string;
  readonly #environment: NodeJS.ProcessEnv;
  readonly #onVerified: () => void;
  #running: Promise<BootstrapResult> | null = null;

  constructor(options: {
    bundlePath: string;
    manifestPath: string;
    logPath: string;
    minimumRuntime: string;
    appVersion: string;
    channel: DesktopBuildChannel;
    bootId: string;
    environment?: NodeJS.ProcessEnv;
    /** Runs in each attempt after the bundle passes its integrity check and before it is spawned. */
    onVerified?: () => void;
  }) {
    this.#bundlePath = options.bundlePath;
    this.#manifestPath = options.manifestPath;
    this.#logPath = options.logPath;
    this.#minimumRuntime = options.minimumRuntime;
    this.#appVersion = options.appVersion;
    this.#channel = options.channel;
    this.#bootId = options.bootId;
    this.#onVerified = options.onVerified ?? (() => undefined);
    const { COMPOZY_ACCOUNT_TOKEN: accountToken, ...environment } =
      options.environment ?? process.env;
    if (accountToken !== undefined) environment.COMPOZY_INTERNAL_ACCOUNT_TOKEN = accountToken;
    this.#environment = environment;
  }

  /** Observes one bootstrap attempt; aborting stops the observer without stopping its detached daemon. */
  async run(
    onEvent: (event: BootstrapEvent) => Promise<void>,
    signal?: AbortSignal
  ): Promise<BootstrapResult> {
    if (this.#running) return await this.#running;
    const attempt = this.#execute(onEvent, signal);
    this.#running = attempt;
    try {
      return await attempt;
    } finally {
      this.#running = null;
    }
  }

  async #execute(
    onEvent: (event: BootstrapEvent) => Promise<void>,
    signal?: AbortSignal
  ): Promise<BootstrapResult> {
    await verifyRuntimeBundle(this.#bundlePath, this.#manifestPath);
    signal?.throwIfAborted();
    this.#onVerified();
    await ensurePrivateDirectory(dirname(this.#logPath), true);
    // Windows locks a process's working directory. Use the profile directory so uninstall can
    // remove the installation and test teardown can remove the Compozy home.
    const windows = process.platform === "win32";
    const cwd = windows ? homedir() : dirname(this.#logPath);
    let environment = this.#environment;
    const configuredHome = environment.COMPOZY_HOME?.trim();
    if (windows && configuredHome) {
      const home = resolve(configuredHome);
      if (home !== resolve(cwd, configuredHome)) {
        environment = { ...environment, COMPOZY_HOME: home };
      }
    }
    const child = spawn(
      this.#bundlePath,
      [
        "daemon",
        "bootstrap",
        "--bundle-path",
        this.#bundlePath,
        "--minimum-runtime",
        this.#minimumRuntime,
        "--app-version",
        this.#appVersion,
        "--channel",
        this.#channel,
        // The shell opens once the runtime serves reads; sessions keep resuming behind the product.
        "--ready-phase",
        "serving",
        "-o",
        "jsonl",
      ],
      {
        cwd,
        env: environment,
        stdio: ["ignore", "pipe", "pipe"],
        windowsHide: true,
        // This child observes bootstrap; the runtime daemon is detached and remains alive.
        signal,
      }
    );
    if (!child.stdout || !child.stderr)
      throw new DesktopBootError(m.desktop_boot_streams_unavailable);
    const exit = new Promise<number | null>((resolve, reject) => {
      child.once("error", reject);
      child.once("close", resolve);
    });
    // Observe spawn/abort rejection immediately while stdout is still being drained.
    void exit.catch(() => undefined);
    let ready: BootstrapResult | null = null;
    let failure = "";
    let stderr = "";
    child.stderr.setEncoding("utf8");
    child.stderr.on("data", (chunk: string) => {
      stderr = `${stderr}${chunk}`.slice(-MAXIMUM_STDERR_BYTES);
    });
    const output = createInterface({ input: child.stdout, crlfDelay: Infinity });
    for await (const line of output) {
      const event = parseBootstrapEvent(line);
      if (!event) throw new DesktopBootError(m.desktop_boot_invalid_event);
      await appendLogLine(
        this.#logPath,
        `${JSON.stringify(bootstrapLogRecord(event, this.#bootId, new Date()))}\n`
      );
      if (event.status === "failed") failure = event.message.trim();
      await onEvent(event);
      if (event.phase === "ready" && event.status === "completed" && event.daemon) {
        if (!event.resolution) throw new DesktopBootError(m.desktop_boot_missing_resolution);
        ready = { ...event.daemon, resolution: event.resolution };
      }
    }
    const exitCode = await exit;
    if (exitCode !== 0 || !ready) {
      // A process that ends before its first event has its reason only on stderr.
      const reason =
        failure ||
        stderr
          .split(/\r?\n/u)
          .filter(line => !RUNTIME_LOG_LINE.test(line))
          .join("\n")
          .trim();
      if (reason) throw new Error(reason);
      throw new DesktopBootError(m.desktop_boot_runtime_start_failed);
    }
    return ready;
  }
}
