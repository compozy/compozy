import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
import { isSingular } from "@/lib/plural";
import type { SessionMonitorPayload } from "../adapters/session-monitor-api";

/** Composer trigger aria: "Monitors, {N} active". */
export function monitorControlLabel(active: number, locale: Locale): string {
  return isSingular(active, locale)
    ? m.session_status_monitors_active_one({ count: active }, { locale })
    : m.session_status_monitors_active_other({ count: active }, { locale });
}

/** What one monitor waits for, in plain words. */
export function monitorWatchLabel(monitor: SessionMonitorPayload, locale: Locale): string {
  if (monitor.kind === "timer") return m.session_status_timer({}, { locale });
  if (monitor.kind === "pull_request") {
    return monitor.branch
      ? m.session_status_pull_request_on_branch({ branch: monitor.branch }, { locale })
      : m.session_status_pull_request({}, { locale });
  }
  if (monitor.kind === "session") {
    const count = monitor.target_session_ids?.length ?? 0;
    const noun =
      count === 1
        ? m.session_status_session_2({}, { locale })
        : m.session_status_sessions({}, { locale });
    return monitor.until === "any"
      ? m.session_status_any_of_count_noun({ count, noun }, { locale })
      : m.session_status_all_of_count_noun({ count, noun }, { locale });
  }
  if (monitor.until === "match" && monitor.pattern) {
    return m.session_status_terminal_output_matches_pattern(
      { pattern: monitor.pattern },
      { locale }
    );
  }
  return m.session_status_terminal_exits({}, { locale });
}

/** Delivering monitors already fired and are waking the session. */
export function monitorIsWaking(monitor: SessionMonitorPayload): boolean {
  return monitor.status === "delivering";
}
