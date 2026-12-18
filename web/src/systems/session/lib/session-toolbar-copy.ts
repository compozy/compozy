import { workspaceWorkingLabel } from "@/systems/workspace/lib/workspace-working-label";
import type { SessionListGroupSpec } from "./session-list-groups";

/**
 * Copy for the session-list toolbar toggles. Breadth is not here: the topbar
 * globe owns it for every list (ADR-004); this owns whether the list shows the
 * archive or the sessions parked in Later.
 */
export const SESSION_ARCHIVED_COPY = {
  controlName: "Archived",
  tooltipOn: "Showing archived sessions",
  tooltipOff: "Showing active sessions",
  liveOn: "Archived sessions",
  liveOff: "Active sessions",
} as const;

export const SESSION_LATER_COPY = {
  controlName: "Later",
  tooltipOn: "Showing sessions in Later",
  tooltipOff: "Later",
  liveOn: "Sessions in Later",
  liveOff: "Active sessions",
} as const;

export const SESSION_PINNED_COPY = {
  controlName: "Pinned",
  tooltipOn: "Showing pinned sessions",
  tooltipOff: "Pinned",
  liveOn: "Pinned sessions",
  liveOff: "Active sessions",
} as const;

/**
 * The sidebar's collapsed-header leading glyph name: it draws needs-you over working
 * (#1926), so its name reports both, e.g. "1 needs you, 4 sessions working".
 */
export function sessionListLeadingSignalLabel(
  group: Pick<SessionListGroupSpec, "needsYou" | "working">
): string | null {
  const parts = [
    group.needsYou > 0 ? needsYouLabel(group.needsYou) : null,
    group.working > 0 ? workspaceWorkingLabel(group.working) : null,
  ].filter(part => part !== null);
  return parts.length > 0 ? parts.join(", ") : null;
}

export function needsYouLabel(count: number): string {
  return `${count} need${count === 1 ? "s" : ""} you`;
}
