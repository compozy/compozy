const BOOTSTRAP_PHASE_VALUES = [
  "resolve",
  "attach",
  "provision",
  "upgrade",
  "start",
  "ready",
  "failed",
] as const;
export type BootstrapPhase = (typeof BOOTSTRAP_PHASE_VALUES)[number];
const BOOTSTRAP_STATUS_VALUES = ["started", "completed", "retrying", "failed"] as const;
export type BootstrapStatus = (typeof BOOTSTRAP_STATUS_VALUES)[number];
const BOOTSTRAP_RESOLUTION_VALUES = ["attach", "start", "provision"] as const;
export type BootstrapResolution = (typeof BOOTSTRAP_RESOLUTION_VALUES)[number];

export interface BootstrapEvent {
  readonly type: "bootstrap";
  readonly phase: BootstrapPhase;
  readonly status: BootstrapStatus;
  readonly message: string;
  readonly resolution?: BootstrapResolution;
  readonly attempt?: number;
  readonly backoff_ms?: number;
  /** Refines the phase; "migrate" means the replacement runtime is upgrading persisted data. */
  readonly stage?: "migrate";
  readonly pct?: number;
  /** Determinate data-upgrade progress on `migrate` events; `total` is 0 while still counting. */
  readonly completed?: number;
  readonly total?: number;
  /** The runtime's migration stage name, e.g. "session_history_upgrade" or "telemetry_relocation". */
  readonly migration?: string;
  /** The runtime transition a provisioning run performs; `from` only when it replaces one. */
  readonly versions?: { readonly from?: string; readonly to: string };
  readonly compatibility?: {
    readonly reason: "runtime_below_minimum" | "app_below_minimum";
    readonly runtime: string;
    readonly needed: string;
  };
  /**
   * Present only when the bootstrap could not load its configuration. The failure is terminal: no
   * runtime answered and a retry reads the same file.
   */
  readonly config?: {
    readonly path?: string;
    readonly unknown_keys?: readonly string[];
    /** 1-based position of invalid TOML. */
    readonly line?: number;
    readonly column?: number;
  };
  /**
   * Present when the copy-then-swap database upgrade fails or retries on `database_in_use`.
   */
  readonly upgrade?: {
    readonly code: string;
    readonly required_bytes?: number;
    readonly path?: string;
    readonly step?: string;
  };
  /** The bootstrap's own failure class; only the classes the shell acts on are read. */
  readonly classification?: string;
  /** The lifecycle phase and step of a runtime that reports them; absent on older runtimes. */
  readonly readiness?: { readonly phase: string; readonly step?: string };
  /**
   * Present while the bootstrap waits on another process's runtime update, restart or start
   * instead of spending a start attempt.
   */
  readonly wait?: { readonly reason: string; readonly owner_pid?: number };
  /** Resolved binary path selected by bootstrap for start diagnostics. */
  readonly runtime_path?: string;
  readonly daemon?: {
    readonly origin: string;
    readonly version: string;
    readonly pid: number;
    readonly owned: boolean;
  };
}

const PHASES = new Set<string>(BOOTSTRAP_PHASE_VALUES);
const STATUSES = new Set<string>(BOOTSTRAP_STATUS_VALUES);
const RESOLUTIONS = new Set<string>(BOOTSTRAP_RESOLUTION_VALUES);

export function validDaemonOrigin(value: unknown): value is string {
  if (typeof value !== "string") return false;
  try {
    const origin = new URL(value);
    return (
      (origin.protocol === "http:" || origin.protocol === "https:") &&
      (origin.hostname === "127.0.0.1" ||
        origin.hostname === "localhost" ||
        origin.hostname === "[::1]") &&
      origin.username === "" &&
      origin.password === ""
    );
  } catch {
    return false;
  }
}

function optionalPosition(value: unknown): boolean {
  return (
    value === undefined || (typeof value === "number" && Number.isSafeInteger(value) && value >= 1)
  );
}

function validConfigFailure(value: unknown): boolean {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const config = value as Record<string, unknown>;
  if (config.path !== undefined && typeof config.path !== "string") return false;
  const keys = config.unknown_keys;
  if (keys !== undefined && !(Array.isArray(keys) && keys.every(key => typeof key === "string"))) {
    return false;
  }
  return optionalPosition(config.line) && optionalPosition(config.column);
}

function validUpgradeFailure(value: unknown): boolean {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const upgrade = value as Record<string, unknown>;
  if (typeof upgrade.code !== "string" || upgrade.code.trim() === "") return false;
  if (
    upgrade.required_bytes !== undefined &&
    (typeof upgrade.required_bytes !== "number" ||
      !Number.isSafeInteger(upgrade.required_bytes) ||
      upgrade.required_bytes < 0)
  ) {
    return false;
  }
  if (upgrade.path !== undefined && typeof upgrade.path !== "string") return false;
  return upgrade.step === undefined || typeof upgrade.step === "string";
}

function validReadiness(value: unknown): boolean {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const readiness = value as Record<string, unknown>;
  return (
    typeof readiness.phase === "string" &&
    readiness.phase.trim() !== "" &&
    (readiness.step === undefined || typeof readiness.step === "string")
  );
}

function validWait(value: unknown): boolean {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const wait = value as Record<string, unknown>;
  return (
    typeof wait.reason === "string" && wait.reason.trim() !== "" && optionalPosition(wait.owner_pid)
  );
}

export function parseBootstrapEvent(line: string): BootstrapEvent | null {
  let value: unknown;
  try {
    value = JSON.parse(line);
  } catch {
    return null;
  }
  if (!value || typeof value !== "object") return null;
  const record = value as Record<string, unknown>;
  if (
    record.type !== "bootstrap" ||
    typeof record.phase !== "string" ||
    !PHASES.has(record.phase as BootstrapPhase) ||
    typeof record.status !== "string" ||
    !STATUSES.has(record.status as BootstrapStatus) ||
    typeof record.message !== "string"
  ) {
    return null;
  }
  if (record.compatibility !== undefined) {
    if (!record.compatibility || typeof record.compatibility !== "object") return null;
    const compatibility = record.compatibility as Record<string, unknown>;
    if (
      (compatibility.reason !== "runtime_below_minimum" &&
        compatibility.reason !== "app_below_minimum") ||
      typeof compatibility.runtime !== "string" ||
      compatibility.runtime.trim() === "" ||
      typeof compatibility.needed !== "string" ||
      compatibility.needed.trim() === ""
    ) {
      return null;
    }
  }
  if (
    record.resolution !== undefined &&
    (typeof record.resolution !== "string" || !RESOLUTIONS.has(record.resolution))
  ) {
    return null;
  }
  if (
    record.attempt !== undefined &&
    (typeof record.attempt !== "number" ||
      !Number.isSafeInteger(record.attempt) ||
      record.attempt < 1 ||
      record.attempt > 5)
  ) {
    return null;
  }
  if (
    record.backoff_ms !== undefined &&
    (typeof record.backoff_ms !== "number" ||
      !Number.isSafeInteger(record.backoff_ms) ||
      record.backoff_ms < 0)
  ) {
    return null;
  }
  if (record.stage !== undefined && record.stage !== "migrate") return null;
  if (
    record.pct !== undefined &&
    (typeof record.pct !== "number" ||
      !Number.isSafeInteger(record.pct) ||
      record.pct < 0 ||
      record.pct > 100)
  ) {
    return null;
  }
  for (const count of [record.completed, record.total]) {
    if (
      count !== undefined &&
      (typeof count !== "number" || !Number.isSafeInteger(count) || count < 0)
    ) {
      return null;
    }
  }
  if (
    record.migration !== undefined &&
    (typeof record.migration !== "string" || record.migration.trim() === "")
  ) {
    return null;
  }
  if (record.versions !== undefined) {
    if (!record.versions || typeof record.versions !== "object") return null;
    const versions = record.versions as Record<string, unknown>;
    if (
      typeof versions.to !== "string" ||
      versions.to.trim() === "" ||
      (versions.from !== undefined &&
        (typeof versions.from !== "string" || versions.from.trim() === ""))
    ) {
      return null;
    }
  }
  if (record.config !== undefined && !validConfigFailure(record.config)) return null;
  if (record.upgrade !== undefined && !validUpgradeFailure(record.upgrade)) return null;
  if (record.classification !== undefined && typeof record.classification !== "string") return null;
  if (record.readiness !== undefined && !validReadiness(record.readiness)) return null;
  if (record.wait !== undefined && !validWait(record.wait)) return null;
  if (
    record.runtime_path !== undefined &&
    (typeof record.runtime_path !== "string" || record.runtime_path.trim() === "")
  ) {
    return null;
  }
  if (record.daemon !== undefined) {
    if (!record.daemon || typeof record.daemon !== "object") return null;
    const daemon = record.daemon as Record<string, unknown>;
    if (
      !validDaemonOrigin(daemon.origin) ||
      typeof daemon.version !== "string" ||
      typeof daemon.pid !== "number" ||
      !Number.isSafeInteger(daemon.pid) ||
      daemon.pid < 1 ||
      typeof daemon.owned !== "boolean"
    ) {
      return null;
    }
  }
  return value as BootstrapEvent;
}

/** Projects one bootstrap event into its persisted desktop-bootstrap.jsonl diagnostic record. */
export function bootstrapLogRecord(
  event: BootstrapEvent,
  bootId: string,
  at: Date
): Record<string, unknown> {
  return {
    timestamp: at.toISOString(),
    level: event.status === "failed" ? "ERROR" : "INFO",
    boot_id: bootId,
    message: event.message,
    phase: event.phase,
    status: event.status,
    ...(event.resolution ? { resolution: event.resolution } : {}),
    ...(event.stage ? { stage: event.stage } : {}),
    ...(event.pct === undefined ? {} : { pct: event.pct }),
    ...(event.upgrade ? { upgrade: event.upgrade } : {}),
    ...(event.readiness ? { readiness: event.readiness } : {}),
    ...(event.wait ? { wait: event.wait } : {}),
    ...(event.runtime_path ? { runtime_path: event.runtime_path } : {}),
    ...(event.daemon ? { daemon: event.daemon } : {}),
  };
}
