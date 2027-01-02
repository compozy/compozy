const GENERAL_SETTINGS_PATH = "/settings/general";
const RESTART_ID_PREFIX = "rst-";
/** The resource that an earlier version wrote. It names no restart, so it opens the newest one. */
const DAEMON_RESOURCE = "daemon";
const NEWEST_RESTART = "newest";

/** What a restart notice says it is about. */
export interface RestartNoticeSource {
  action?: string;
  resource?: string;
}

/** The restart that a link to Settings › General names. */
export interface RestartReportTarget {
  /** Absent for the newest restart. */
  restartId?: string;
  /** Each notice is its own visit, so a later notice shows the report again. */
  visit: string;
}

/** True for a notice of the daemon about a restart, and false for another use of the same words. */
export function isRestartNotice({ action, resource }: RestartNoticeSource): boolean {
  if (action === "restart_paused" && resource === DAEMON_RESOURCE) return true;
  return (
    (action === "restart_report" || action === "restart_paused") &&
    resource !== undefined &&
    resource.startsWith(RESTART_ID_PREFIX)
  );
}

/** Settings › General at the restart of a notice. Null for a notice about something else. */
export function restartNoticeLocation(
  notice: RestartNoticeSource,
  noticeId: string
): { pathname: string; search: Record<string, string> } | null {
  if (!isRestartNotice(notice)) return null;
  const restart =
    notice.resource && notice.resource !== DAEMON_RESOURCE ? notice.resource : NEWEST_RESTART;
  return { pathname: GENERAL_SETTINGS_PATH, search: { restart, notice: noticeId } };
}

/** The restart that a Settings › General route names, or undefined when it names none. */
export function restartReportTargetFromSearch(
  search: Record<string, unknown>
): RestartReportTarget | undefined {
  const restart = typeof search.restart === "string" ? search.restart.trim() : "";
  if (restart === "") return undefined;
  const visit = JSON.stringify([restart, search.notice ?? null]);
  return restart.startsWith(RESTART_ID_PREFIX) ? { restartId: restart, visit } : { visit };
}
