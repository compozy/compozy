import { baseLocale, getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_boot";
import type { BootstrapEvent } from "../bootstrap/bootstrap-event";
import type { BootProgress, ShellSnapshot } from "../state/app-state";
import { publicSafeText } from "../state/public-safe-text";

/** The stage that checks interrupted sessions after the data upgrade. */
const SESSION_RECOVERY = "session_recovery";
/** Migration stages whose unit is a session database; every other stage counts records. */
const SESSION_MIGRATIONS = new Set(["session_history_upgrade", SESSION_RECOVERY]);

function skewSnapshot(event: BootstrapEvent): ShellSnapshot | null {
  if (!event.compatibility) return null;
  return {
    state: "skew",
    runtime: event.compatibility.runtime,
    needed: event.compatibility.needed,
    newer: event.compatibility.reason === "app_below_minimum",
  };
}

/** Unknown keys named in the detail line; the rest are counted so the file path stays visible. */
const NAMED_UNKNOWN_KEYS = 5;

/**
 * Says what is wrong with the config file and where, from the typed failure. A failure with no
 * typed cause keeps the bootstrap's own message.
 */
function configFailureMessage(event: BootstrapEvent, locale: Locale): string {
  const config = event.config;
  const path = config?.path?.trim() || "config.toml";
  const keys = config?.unknown_keys ?? [];
  if (keys.length > 0) {
    const named = keys.slice(0, NAMED_UNKNOWN_KEYS).join(", ");
    const rest = keys.length - NAMED_UNKNOWN_KEYS;
    const list = rest > 0 ? m.desktop_boot_rest({ named, rest }, { locale }) : named;
    return keys.length === 1
      ? m.desktop_boot_unknown_setting({ list, path }, { locale })
      : m.desktop_boot_unknown_settings({ list, path }, { locale });
  }
  if (config?.line !== undefined) {
    const column =
      config.column === undefined
        ? ""
        : m.desktop_boot_column({ column: config.column }, { locale });
    return m.desktop_boot_invalid_config({ line: config.line, column, path }, { locale });
  }
  return event.message;
}

/** The bootstrap gave up waiting for another process's runtime update, restart or start. */
const MUTATION_BUSY = "mutation-in-progress";

function formatBytes(bytes: number, locale: Locale): string {
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KB", "MB", "GB", "TB"] as const;
  let value = bytes / 1024;
  let index = 0;
  while (value >= 1024 && index < units.length - 1) {
    value /= 1024;
    index += 1;
  }
  const rounded =
    value >= 100
      ? Math.round(value).toString()
      : value.toLocaleString(locale, { maximumFractionDigits: 1 });
  return `${rounded} ${units[index]}`;
}

function upgradeFailureMessage(event: BootstrapEvent, locale: Locale): string {
  const safe = m.desktop_boot_safe({}, { locale });
  const upgrade = event.upgrade;
  if (!upgrade) return event.message;
  switch (upgrade.code) {
    case "database_upgrade_disk_space": {
      const location = upgrade.path?.trim();
      if (upgrade.required_bytes !== undefined && upgrade.required_bytes > 0) {
        const needed = formatBytes(upgrade.required_bytes, locale);
        return location
          ? m.desktop_boot_disk_location({ needed, location, safe }, { locale })
          : m.desktop_boot_disk({ needed, safe }, { locale });
      }
      return m.desktop_boot_more_space({ safe }, { locale });
    }
    case "database_in_use":
      return m.desktop_boot_close({ safe }, { locale });
    default:
      return m.desktop_boot_send({ safe }, { locale });
  }
}

function failureCode(event: BootstrapEvent): string {
  if (event.upgrade?.code) return event.upgrade.code;
  if (event.config) return "config_invalid";
  if (event.classification === MUTATION_BUSY) return "update_lock_held";
  // The CLI reports a stalled data upgrade as a start failure and again as the provision failure.
  if (/data upgrade .* stopped progressing/iu.test(event.message)) return "runtime_upgrade_stalled";
  if (event.phase === "provision") {
    if (/permission|operation not permitted|access denied/iu.test(event.message)) {
      return "provision_permission";
    }
    if (/no space|disk full/iu.test(event.message)) return "provision_disk_space";
    // The app brings the runtime, so no other failure of this phase is about the network. An
    // older CLI refuses an app record with a new code, so the failure keeps a known one.
  }
  if (event.phase === "attach" || event.phase === "ready") return "runtime_unhealthy";
  return "runtime_start_failed";
}

/**
 * The runtime transition this boot performs. A provisioning event names it; later events of the
 * same boot keep it, so the window can say what changed until the product opens.
 */
function versions(
  event: BootstrapEvent,
  previous: ShellSnapshot | undefined
): Pick<ShellSnapshot, "from_version" | "to_version"> {
  if (event.versions) {
    return {
      ...(event.versions.from ? { from_version: event.versions.from } : {}),
      to_version: event.versions.to,
    };
  }
  return {
    ...(previous?.from_version ? { from_version: previous.from_version } : {}),
    ...(previous?.to_version ? { to_version: previous.to_version } : {}),
  };
}

function failureMessage(event: BootstrapEvent, locale: Locale): string {
  if (event.upgrade) return upgradeFailureMessage(event, locale);
  if (event.config) return configFailureMessage(event, locale);
  if (event.classification === MUTATION_BUSY) {
    return m.desktop_boot_update_lock({}, { locale });
  }
  return event.message;
}

/** What the runtime or the bootstrap is waiting on, when the event says. */
function bootProgress(event: BootstrapEvent): Pick<ShellSnapshot, "boot"> {
  const waiting = event.wait?.reason === "runtime_mutation" ? event.wait : undefined;
  const retryReason =
    event.status === "retrying" && event.upgrade?.code === "database_in_use"
      ? ("database_in_use" as const)
      : undefined;
  const boot: BootProgress = {
    ...(event.readiness ? { readiness: event.readiness.phase } : {}),
    ...(event.readiness?.step ? { step: event.readiness.step } : {}),
    ...(waiting ? { wait: "runtime_mutation" as const } : {}),
    ...(waiting?.owner_pid === undefined ? {} : { owner_pid: waiting.owner_pid }),
    ...(retryReason ? { retry_reason: retryReason } : {}),
  };
  return Object.keys(boot).length > 0 ? { boot } : {};
}

function migrationWork(event: BootstrapEvent): Partial<ShellSnapshot> {
  return {
    ...(event.pct === undefined ? {} : { pct: event.pct }),
    ...(event.completed === undefined ? {} : { completed: event.completed }),
    ...(event.total === undefined ? {} : { total: event.total }),
    ...(event.migration === undefined
      ? {}
      : { work: SESSION_MIGRATIONS.has(event.migration) ? "sessions" : "records" }),
    // The check is a runtime step and no upgrade, so the window names the step.
    ...(event.migration === SESSION_RECOVERY
      ? { boot: { readiness: "starting", step: "bootSessionRepair" } }
      : {}),
  };
}

/** An announced data upgrade stays the current step while the new runtime replaces the previous one. */
function provisionStage(
  event: BootstrapEvent,
  previous: ShellSnapshot | undefined
): "verify" | "migrate" | "install" {
  if (event.status === "completed") return "verify";
  return event.readiness && previous?.stage === "migrate" ? "migrate" : "install";
}

export function bootstrapSnapshot(
  event: BootstrapEvent,
  logPath = "desktop-bootstrap.jsonl",
  previous?: ShellSnapshot
): ShellSnapshot {
  const currentAttempt = previous?.attempt ?? 1;
  if (event.status === "failed" || event.phase === "failed") {
    const skew = skewSnapshot(event);
    if (skew) return skew;
    // A terminal failure omits the attempt; the window keeps the one the start reached. A config
    // failure, a wait on another process, or a non-retryable upgrade failure carries no attempt.
    const reached = event.attempt ?? previous?.attempt;
    const nonRetryableUpgrade =
      event.upgrade !== undefined && event.upgrade.code !== "database_in_use";
    const attempt =
      event.config || event.classification === MUTATION_BUSY || nonRetryableUpgrade
        ? undefined
        : reached;
    const upgradePath = event.upgrade?.path?.trim();
    const upgradeStep = event.upgrade?.step?.trim();
    const locale = getLocale();
    return {
      state: "error",
      ...(attempt === undefined ? {} : { attempt }),
      ...versions(event, previous),
      ...(locale !== baseLocale
        ? {
            boot: {
              failure: publicSafeText(
                failureMessage(event, locale),
                m.desktop_boot_runtime_start_failed({}, { locale })
              ),
            },
          }
        : {}),
      error: {
        code: failureCode(event),
        safe_message: publicSafeText(
          failureMessage(event, baseLocale),
          m.desktop_boot_runtime_start_failed({}, { locale: baseLocale })
        ),
        log_path: logPath,
        ...(event.upgrade?.required_bytes === undefined
          ? {}
          : { required_bytes: event.upgrade.required_bytes }),
        ...(upgradePath ? { path: upgradePath } : {}),
        ...(upgradeStep ? { step: upgradeStep } : {}),
      },
    };
  }
  switch (event.phase) {
    case "resolve":
      return { state: "resolving" };
    case "attach":
      return { state: "attaching", ...versions(event, previous), ...bootProgress(event) };
    case "upgrade":
      return {
        state: "provisioning",
        stage: "migrate",
        ...versions(event, previous),
      };
    case "provision":
      if (event.stage === "migrate") {
        return {
          state: "provisioning",
          stage: "migrate",
          ...versions(event, previous),
          ...migrationWork(event),
        };
      }
      return {
        state: "provisioning",
        stage: provisionStage(event, previous),
        ...versions(event, previous),
        ...bootProgress(event),
      };
    case "start":
      return {
        state: "starting",
        stage: "start",
        attempt: event.attempt ?? currentAttempt,
        ...versions(event, previous),
        ...bootProgress(event),
      };
    case "ready":
      return event.resolution === "attach"
        ? { state: "attaching", stage: "ready", ...versions(event, previous) }
        : {
            state: "starting",
            stage: "ready",
            attempt: event.attempt ?? currentAttempt,
            ...versions(event, previous),
          };
  }
}
