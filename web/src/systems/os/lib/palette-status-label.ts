import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_core";

const stateLabels = new Map([
  ["draft", m.shell_core_state_draft],
  ["pending", m.shell_core_state_pending],
  ["blocked", m.shell_core_state_blocked],
  ["needs_attention", m.shell_core_state_needs_attention],
  ["ready", m.shell_core_state_ready],
  ["in_progress", m.shell_core_state_in_progress],
  ["completed", m.shell_core_state_completed],
  ["failed", m.shell_core_state_failed],
  ["canceled", m.shell_core_state_canceled],
  ["queued", m.shell_core_state_queued],
  ["running", m.shell_core_state_running],
  ["done", m.shell_core_state_done],
  ["missing", m.shell_core_state_missing],
  ["disabled", m.shell_core_state_disabled],
  ["healthy", m.shell_core_state_healthy],
  ["unhealthy", m.shell_core_state_unhealthy],
  ["needs-approval", m.shell_core_state_needs_approval],
  ["active", m.shell_core_state_active],
  ["unknown", m.shell_core_state_unknown],
  ["removing", m.shell_core_state_removing],
  ["removed", m.shell_core_state_removed],
  ["dismissed", m.shell_core_state_dismissed],
  ["exited", m.shell_core_state_exited],
  ["starting", m.shell_core_state_starting],
  ["stopped", m.shell_core_state_stopped],
  ["disconnected", m.shell_core_state_disconnected],
  ["detached", m.shell_core_state_detached],
  ["closing", m.shell_core_state_closing],
  ["closed", m.shell_core_state_closed],
  ["connected", m.shell_core_state_connected],
  ["enabled", m.shell_core_state_enabled],
  ["paused", m.shell_core_state_paused],
  ["waiting", m.shell_core_state_waiting],
  ["idle", m.shell_core_state_idle],
  ["error", m.shell_core_state_error],
  ["degraded", m.shell_core_state_degraded],
  ["installed", m.shell_core_state_installed],
  ["unavailable", m.shell_core_state_unavailable],
  ["disabled_by_policy", m.shell_core_state_disabled_by_policy],
]);

export function paletteStatusLabel(status: string, locale = getLocale()): string {
  const label = stateLabels.get(status);
  if (label) return label({}, { locale });
  return status.replaceAll("_", " ").replace(/^./, value => value.toLocaleUpperCase(locale));
}
