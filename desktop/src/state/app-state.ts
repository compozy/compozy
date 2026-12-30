import { randomUUID } from "node:crypto";
import { readFile } from "node:fs/promises";
import { join } from "node:path";

import { writeFileAtomic } from "../files/atomic-write";
import type { UpdateOperation } from "../update/operation-contract";
import {
  markWindowsSessionEnd,
  readStartupMarker,
  removeStartupMarker,
  writeStartupMarker,
  type StartupMarker,
} from "./startup-marker";

export type ShellStateName =
  | "resolving"
  | "provisioning"
  | "starting"
  | "attaching"
  | "product"
  | "updating"
  | "disconnected"
  | "skew"
  | "error";

export interface PublicShellError {
  readonly code: string;
  readonly safe_message: string;
  readonly log_path: string;
  readonly required_bytes?: number;
  readonly path?: string;
  readonly step?: string;
}

/** What a boot is waiting on right now. The boot window shows it; app.json never records it. */
export interface BootProgress {
  readonly failure?: string;
  /** The runtime lifecycle phase the bootstrap observed, such as "starting" or "serving". */
  readonly readiness?: string;
  /** The runtime's own name for its current step, such as "resumeBootInterruptedSessions". */
  readonly step?: string;
  /** Set while another process's runtime update, restart or start holds the mutation lock. */
  readonly wait?: "runtime_mutation";
  /** The process holding that lock, when it recorded itself. */
  readonly owner_pid?: number;
  /** Set when a bounded retry is waiting on another CompozyOS process holding the database. */
  readonly retry_reason?: "database_in_use";
}

export interface ShellSnapshot {
  readonly state: ShellStateName;
  readonly stage?: "download" | "verify" | "install" | "migrate" | "start" | "ready";
  readonly attempt?: number;
  readonly origin?: string;
  readonly owned?: boolean;
  readonly target?: "app" | "runtime";
  readonly pct?: number;
  /** Determinate data-upgrade work: units done and the stage total (0 while still counting). */
  readonly completed?: number;
  readonly total?: number;
  /** What `completed`/`total` count, so the window can say "sessions" instead of a bare number. */
  readonly work?: "sessions" | "records";
  /** The runtime transition this boot performs: the replaced version (upgrades only) and the target. */
  readonly from_version?: string;
  readonly to_version?: string;
  readonly runtime?: string;
  readonly needed?: string;
  readonly newer?: boolean;
  readonly error?: PublicShellError;
  readonly boot?: BootProgress;
}

/** The snapshot as app.json records it; `boot` is live detail outside the app-state schema. */
function persistedSnapshot(snapshot: ShellSnapshot): Record<string, unknown> {
  const persisted: Record<string, unknown> = { ...snapshot };
  delete persisted.boot;
  return persisted;
}

export interface DiagnosticReport {
  readonly schema_version: 1;
  readonly boot_id: string;
  readonly boot_phase: string;
  readonly app_version: string;
  readonly runtime_version: string | null;
  readonly runtime_owned: boolean | null;
  readonly current_error: {
    readonly code: string;
    readonly safe_message: string;
    readonly step?: string;
  } | null;
  readonly previous_crash: StartupMarker | null;
}

interface AppUpdateState {
  readonly app_state: string;
  readonly runtime_state: string;
  readonly app_available?: string;
  readonly runtime_available?: string;
  readonly operation_id?: string;
  readonly phase?: "download" | "verify" | "install" | "start" | "ready-check" | "ready";
  readonly percent?: number;
}

function operationPhase(operation: UpdateOperation): AppUpdateState["phase"] {
  const phase =
    operation.active_target === "runtime" ? operation.runtime?.phase : operation.app?.phase;
  if (!phase) return undefined;
  if (phase === "downloading") return "download";
  if (phase === "verifying") return "verify";
  if (phase === "swapping") return "install";
  if (phase === "restarting") return "start";
  if (phase === "health-checking") return "ready-check";
  if (phase === "finalized") return "ready";
  if (phase === "applying") return operation.percent >= 100 ? "verify" : "download";
  if (phase === "installer-handoff") return "install";
  if (phase === "restarted") return "start";
  if (phase === "verified") return "ready";
  return undefined;
}

function appTrackState(operation: UpdateOperation): string {
  const app = operation.app;
  if (!app) return "idle";
  if (operation.waiting === "waiting-for-app" || app.phase === "staged") return "staged";
  switch (app.phase) {
    case "failed":
      return "failed";
    case "pending":
      return "accepted";
    default:
      return "applying";
  }
}

function runtimeTrackState(operation: UpdateOperation): string {
  const runtime = operation.runtime;
  if (!runtime) return "idle";
  switch (runtime.phase) {
    case "failed":
    case "rolled-back":
      return "failed";
    case "pending":
      return "accepted";
    default:
      return "applying";
  }
}

export function projectAppUpdateState(operation: UpdateOperation | null): AppUpdateState {
  if (!operation) return { app_state: "idle", runtime_state: "idle" };
  const app = operation.app;
  const runtime = operation.runtime;
  const phase = operationPhase(operation);
  return {
    app_state: appTrackState(operation),
    runtime_state: runtimeTrackState(operation),
    ...(app ? { app_available: app.to_version } : {}),
    ...(runtime ? { runtime_available: runtime.to_version } : {}),
    operation_id: operation.operation_id,
    ...(phase ? { phase } : {}),
    percent: operation.percent,
  };
}

/** How the desktop was installed; the daemon picks the matching release asset from it. */
export type PackageType = "appimage" | "deb" | "pacman" | "rpm";

const PACKAGE_TYPES: readonly string[] = ["appimage", "deb", "pacman", "rpm"];

/**
 * Reads electron-builder's `package-type` resource like electron-updater does: the file wins,
 * then a set `APPIMAGE` means AppImage. Unknown or unreadable values are omitted.
 */
export async function readPackageType(
  resourcesPath: string,
  env: NodeJS.ProcessEnv = process.env
): Promise<PackageType | undefined> {
  const recorded = await readFile(join(resourcesPath, "package-type"), "utf8").then(
    text => text.trim(),
    () => undefined
  );
  if (recorded !== undefined) {
    return PACKAGE_TYPES.includes(recorded) ? (recorded as PackageType) : undefined;
  }
  return env.APPIMAGE ? "appimage" : undefined;
}

export class AppStatePublisher {
  readonly #path: string;
  readonly #readProcessToken: () => Promise<string | undefined>;
  readonly #appVersion: string;
  readonly #channel: string;
  readonly #packageType: PackageType | undefined;
  readonly #startedAt: string;
  readonly #bootId: string;
  readonly #startupMarker: string | null;
  readonly #previousCrash: StartupMarker | null;
  readonly #onPublished: (snapshot: ShellSnapshot) => void;
  readonly #onApplied: (snapshot: ShellSnapshot) => void;
  #snapshot: ShellSnapshot = { state: "resolving" };
  #operation: UpdateOperation | null = null;
  #runtimeVersion: string | null = null;
  #runtimeOwned: boolean | null = null;
  #publication = Promise.resolve();
  #processToken: string | undefined;
  #closed = false;

  constructor(options: {
    path: string;
    appVersion: string;
    channel: string;
    packageType?: PackageType | undefined;
    startedAt: Date;
    bootId?: string;
    startupMarker?: string;
    previousCrash?: StartupMarker | null;
    readProcessToken?: () => Promise<string | undefined>;
    onPublished?: (snapshot: ShellSnapshot) => void;
    /** Receives every snapshot as it becomes current in memory, even when its write fails. */
    onApplied?: (snapshot: ShellSnapshot) => void;
  }) {
    this.#path = options.path;
    this.#readProcessToken = options.readProcessToken ?? readProcessToken;
    this.#appVersion = options.appVersion;
    this.#channel = options.channel;
    this.#packageType = options.packageType;
    this.#startedAt = options.startedAt.toISOString();
    this.#bootId = options.bootId ?? randomUUID();
    this.#startupMarker = options.startupMarker ?? null;
    this.#previousCrash = options.previousCrash ?? null;
    this.#onPublished = options.onPublished ?? (() => undefined);
    this.#onApplied = options.onApplied ?? (() => undefined);
  }

  static async create(options: {
    path: string;
    appVersion: string;
    channel: string;
    /** Defaults to electron-builder's `package-type` resource of the running app. */
    packageType?: PackageType | undefined;
    startedAt: Date;
    bootId?: string;
    startupMarker: string;
    onPublished?: (snapshot: ShellSnapshot) => void;
    onApplied?: (snapshot: ShellSnapshot) => void;
  }): Promise<AppStatePublisher> {
    const previousCrash = await readStartupMarker(options.startupMarker);
    const packageType =
      "packageType" in options
        ? options.packageType
        : await readPackageType(process.resourcesPath).catch(() => undefined);
    const publisher = new AppStatePublisher({ ...options, packageType, previousCrash });
    await publisher.#persistMarker();
    return publisher;
  }

  snapshot(): ShellSnapshot {
    return this.#snapshot;
  }

  diagnosticReport(): DiagnosticReport {
    const error = this.#snapshot.error;
    return {
      schema_version: 1,
      boot_id: this.#bootId,
      boot_phase: this.#snapshot.state,
      app_version: this.#appVersion,
      runtime_version: this.#runtimeVersion,
      runtime_owned: this.#runtimeOwned,
      current_error: error
        ? {
            code: error.code,
            safe_message: error.safe_message,
            ...(error.step ? { step: error.step } : {}),
          }
        : null,
      previous_crash: this.#previousCrash,
    };
  }

  async publish(snapshot: ShellSnapshot): Promise<void> {
    if (this.#closed) return;
    const previousAttempt =
      this.#snapshot.state === "starting" ? this.#snapshot.attempt : undefined;
    this.#snapshot =
      snapshot.state === "starting"
        ? { ...snapshot, attempt: snapshot.attempt ?? previousAttempt ?? 1 }
        : snapshot;
    this.#onApplied(this.#snapshot);
    await this.#persist();
  }

  async setRuntime(version: string | null, owned: boolean): Promise<void> {
    if (this.#closed) return;
    this.#runtimeVersion = version;
    this.#runtimeOwned = owned;
    await this.#persist();
  }

  async setOperation(operation: UpdateOperation | null): Promise<void> {
    if (this.#closed) return;
    this.#operation = operation;
    await this.#persist();
  }

  sessionEnded(): void {
    if (this.#closed) return;
    this.#closed = true;
    if (this.#startupMarker) markWindowsSessionEnd(this.#startupMarker, this.#bootId);
  }

  async markCleanShutdown(): Promise<void> {
    this.#closed = true;
    await this.#publication;
    if (this.#startupMarker) await removeStartupMarker(this.#startupMarker);
  }

  async #persist(): Promise<void> {
    const snapshot = this.#snapshot;
    const record = {
      schema_version: 2,
      pid: process.pid,
      started_at: this.#startedAt,
      app_version: this.#appVersion,
      channel: this.#channel,
      ...(this.#packageType ? { package_type: this.#packageType } : {}),
      diagnostic_report: this.diagnosticReport(),
      ...persistedSnapshot(snapshot),
      update: projectAppUpdateState(this.#operation),
    };
    const write = this.#publication.then(async () => {
      // Token acquisition is optional at creation; retain timestamp identity if procfs is restricted.
      const processToken = (this.#processToken ??= await this.#readProcessToken().catch(
        () => undefined
      ));
      const data = `${JSON.stringify({ ...record, ...(processToken ? { process_token: processToken } : {}) }, null, 2)}\n`;
      await this.#persistMarker();
      await writeFileAtomic(this.#path, data, 0o600);
      this.#onPublished(snapshot);
    });
    // Keep the serialization chain usable; this caller still receives the write failure below.
    this.#publication = write.then(
      () => undefined,
      () => undefined
    );
    await write;
  }

  async #persistMarker(): Promise<void> {
    if (!this.#startupMarker || this.#closed) return;
    await writeStartupMarker(this.#startupMarker, {
      boot_id: this.#bootId,
      boot_phase: this.#snapshot.state,
      started_at: this.#startedAt,
    });
  }
}

async function readProcessToken(): Promise<string | undefined> {
  if (process.platform !== "linux") return undefined;
  const [boot, stat] = await Promise.all([
    readFile("/proc/sys/kernel/random/boot_id", "utf8"),
    readFile(`/proc/${process.pid}/stat`, "utf8"),
  ]);
  const fields = stat
    .slice(stat.lastIndexOf(")") + 1)
    .trim()
    .split(/\s+/);
  const ticks = fields[19];
  if (!boot.trim() || !ticks || !/^\d+$/.test(ticks)) {
    throw new Error("Invalid Linux process identity");
  }
  return `${boot.trim()}:${ticks}`;
}

export function watchSessionEnd(
  app: Electron.App,
  publisher: () => AppStatePublisher | null,
  report: (error: unknown) => void
) {
  if (process.platform === "win32") {
    app.on("browser-window-created", (_event, window) => {
      window.once("session-end", () => {
        try {
          publisher()?.sessionEnded();
        } catch (error) {
          report(error);
        }
      });
    });
  }
}
