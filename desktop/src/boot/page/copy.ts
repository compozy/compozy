import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_boot";
import type { ShellSnapshot, ShellStateName } from "../../state/app-state";
import { publicSafeText } from "../../state/public-safe-text";
import type { JourneyView, StepId } from "./journey";
import { readinessLine, SESSION_CHECK_STEP, waitLine } from "./readiness-copy";

const TITLES: Record<ShellStateName, typeof m.desktop_boot_resolving> = {
  resolving: m.desktop_boot_resolving,
  provisioning: m.desktop_boot_provisioning,
  starting: m.desktop_boot_starting,
  attaching: m.desktop_boot_attaching,
  product: m.desktop_boot_ready_title,
  updating: m.desktop_boot_updating,
  disconnected: m.desktop_boot_unavailable,
  skew: m.desktop_boot_skew,
  error: m.desktop_boot_error,
};

const WORK_NAMES: Record<StepId, typeof m.desktop_boot_download_runtime> = {
  download: m.desktop_boot_download_runtime,
  verify: m.desktop_boot_verify_runtime,
  install: m.desktop_boot_install_runtime,
  migrate: m.desktop_boot_upgrade_data,
  start: m.desktop_boot_start_runtime,
  connect: m.desktop_boot_connecting,
};

const ERROR_TITLES: Readonly<Record<string, typeof m.desktop_boot_disk_space>> = {
  database_upgrade_disk_space: m.desktop_boot_disk_space,
  database_in_use: m.desktop_boot_in_use,
  database_upgrade_failed: m.desktop_boot_upgrade_failed,
};

/** Formats a backend upgrade step identifier such as "step_4_convert" as "Step 4". */
export function formatUpgradeStep(step: unknown): string {
  const text = publicSafeText(step, "");
  if (!text) return "";
  const match = /^step_(\d+)(?:_|$)/iu.exec(text);
  return match ? m.desktop_boot_step({ number: match[1]! }, { locale: getLocale() }) : text;
}

/** The headline: errors name their cause; journeys that upgrade data read as an update. */
export function titleFor(snapshot: ShellSnapshot, view: JourneyView): string {
  const locale = getLocale();
  if (snapshot.state === "error") {
    const code = snapshot.error?.code;
    return (
      (code && Object.hasOwn(ERROR_TITLES, code) && ERROR_TITLES[code]?.({}, { locale })) ||
      TITLES.error({}, { locale })
    );
  }
  const inJourney = view.layout === "journey";
  if (inJourney && (snapshot.from_version || (view.current === "migrate" && view.work === null))) {
    return m.desktop_boot_updating({}, { locale });
  }
  if (inJourney && snapshot.state !== "updating") return TITLES.provisioning({}, { locale });
  return TITLES[snapshot.state]({}, { locale });
}

function skewMessage(snapshot: ShellSnapshot): string {
  const runtime = publicSafeText(snapshot.runtime, "");
  const needed = publicSafeText(snapshot.needed, "");
  return snapshot.newer === true
    ? m.desktop_boot_newer({ needed, runtime }, { locale: getLocale() })
    : m.desktop_boot_older({ runtime, needed }, { locale: getLocale() });
}

/** The one-line reason under the headline; null when the headline says enough. */
export function detailFor(
  snapshot: ShellSnapshot & { message?: unknown },
  view: JourneyView
): string | null {
  const message = publicSafeText(snapshot.message, "");
  if (message) return message;
  const target = snapshot.to_version
    ? m.desktop_boot_target({ version: snapshot.to_version }, { locale: getLocale() })
    : "";
  switch (snapshot.state) {
    case "error":
      return publicSafeText(snapshot.boot?.failure || snapshot.error?.safe_message, "") || null;
    case "skew":
      return skewMessage(snapshot);
    case "disconnected":
      return m.desktop_boot_disconnected({}, { locale: getLocale() });
    case "updating":
      return m.desktop_boot_pause({}, { locale: getLocale() });
    default:
      break;
  }
  const waiting = waitLine(snapshot.boot);
  if (waiting) return waiting;
  const step = readinessLine(snapshot.boot);
  if (step) return step;
  if (view.current === "migrate") {
    if (
      snapshot.completed === undefined &&
      snapshot.total === undefined &&
      snapshot.pct === undefined
    ) {
      return m.desktop_boot_prepare({}, { locale: getLocale() });
    }
    return snapshot.work === "sessions"
      ? m.desktop_boot_history({ target }, { locale: getLocale() })
      : m.desktop_boot_data({ target }, { locale: getLocale() });
  }
  if (view.layout === "journey" && view.current === "install") {
    return snapshot.from_version
      ? m.desktop_boot_install_new({}, { locale: getLocale() })
      : m.desktop_boot_install_first({}, { locale: getLocale() });
  }
  if (snapshot.state === "starting" && snapshot.boot?.retry_reason === "database_in_use") {
    return m.desktop_boot_busy({}, { locale: getLocale() });
  }
  if (view.layout === "journey" && (view.current === "start" || view.current === "connect")) {
    return m.desktop_boot_start_data({}, { locale: getLocale() });
  }
  if (snapshot.state === "starting" && (snapshot.attempt ?? 1) > 1) {
    return m.desktop_boot_retry_runtime({}, { locale: getLocale() });
  }
  return null;
}

export function workNameFor(step: StepId, snapshot: ShellSnapshot): string {
  if (step === "migrate" && snapshot.boot?.step === SESSION_CHECK_STEP)
    return m.desktop_boot_check_sessions({}, { locale: getLocale() });
  if (step === "migrate" && snapshot.work === "sessions")
    return m.desktop_boot_upgrade_sessions({}, { locale: getLocale() });
  if (step === "migrate" && snapshot.work === undefined)
    return m.desktop_boot_update_data({}, { locale: getLocale() });
  return WORK_NAMES[step]({}, { locale: getLocale() });
}

/** Remaining time in plain words, or a holding line while the rate is unknown. */
export function estimateFor(minutesLeft: number | null, total: number, stalled: boolean): string {
  if (stalled) return m.desktop_boot_waiting_runtime({}, { locale: getLocale() });
  if (total <= 0) return m.desktop_boot_counting({}, { locale: getLocale() });
  if (minutesLeft === null) return m.desktop_boot_estimating({}, { locale: getLocale() });
  if (minutesLeft < 1) return m.desktop_boot_minute({}, { locale: getLocale() });
  if (minutesLeft < 90)
    return m.desktop_boot_minutes({ count: Math.round(minutesLeft) }, { locale: getLocale() });
  return m.desktop_boot_hours({ count: Math.round(minutesLeft / 60) }, { locale: getLocale() });
}

/** `m:ss` under an hour, `h:mm:ss` above: a clock reads as "still counting" at a glance. */
export function clock(seconds: number): string {
  const hours = Math.floor(seconds / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  const rest = String(seconds % 60).padStart(2, "0");
  return hours > 0 ? `${hours}:${String(minutes).padStart(2, "0")}:${rest}` : `${minutes}:${rest}`;
}

/** The status line's word; the state mark beside it carries the same tone. */
export function statusWordFor(snapshot: ShellSnapshot, view: JourneyView): string {
  switch (snapshot.state) {
    case "product":
      return m.desktop_boot_ready({}, { locale: getLocale() });
    case "disconnected":
      return m.desktop_boot_reconnecting({}, { locale: getLocale() });
    case "skew":
      return m.desktop_boot_needs_you({}, { locale: getLocale() });
    case "error":
      return m.desktop_boot_failed({}, { locale: getLocale() });
    default:
      // The clock beside the word is total boot time, so a stall reads as waiting, not a duration.
      return view.stalled || snapshot.boot?.wait
        ? m.desktop_boot_waiting({}, { locale: getLocale() })
        : m.desktop_boot_working({}, { locale: getLocale() });
  }
}
