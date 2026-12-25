import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_boot";
import type { BootProgress } from "../../state/app-state";

/** The runtime step that checks interrupted sessions. It also reports counts. */
export const SESSION_CHECK_STEP = "bootSessionRepair";

/**
 * Plain words for the runtime steps a user can wait on. The runtime reports its own step names;
 * any other step, or a newer runtime's, falls back to the phase line.
 */
const STEP_LINES: Readonly<Record<string, typeof m.desktop_boot_checking>> = {
  [SESSION_CHECK_STEP]: m.desktop_boot_checking,
  bootServers: m.desktop_boot_connections,
  reconcileBootInstances: m.desktop_boot_agents,
  recoverBootDelegatedSessions: m.desktop_boot_subagents,
  resumeBootInterruptedSessions: m.desktop_boot_resuming,
  recoverBootMonitors: m.desktop_boot_monitors,
  bootFinalize: m.desktop_boot_list,
};

const PHASE_LINES: Readonly<Record<string, typeof m.desktop_boot_start_data>> = {
  starting: m.desktop_boot_start_data,
  serving: m.desktop_boot_resume,
  stopping: m.desktop_boot_closing,
};

/** The line for the runtime's current lifecycle step, or null when it reports none we name. */
export function readinessLine(boot: BootProgress | undefined): string | null {
  const locale = getLocale();
  if (!boot?.readiness) return null;
  return (
    (boot.step && Object.hasOwn(STEP_LINES, boot.step)
      ? STEP_LINES[boot.step]?.({}, { locale })
      : undefined) ??
    (Object.hasOwn(PHASE_LINES, boot.readiness)
      ? PHASE_LINES[boot.readiness]?.({}, { locale })
      : undefined) ??
    null
  );
}

/** The line shown while another process's update, restart or start holds the runtime. */
export function waitLine(boot: BootProgress | undefined): string | null {
  if (boot?.wait !== "runtime_mutation") return null;
  const owner =
    boot.owner_pid === undefined
      ? ""
      : m.desktop_boot_process({ pid: boot.owner_pid }, { locale: getLocale() });
  return m.desktop_boot_mutation({ owner }, { locale: getLocale() });
}
