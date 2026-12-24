/** One member keeps the same group color and the same face in every view and chart. */
import { runChartGroupColor, type RunChartColor } from "@compozy/ui";

import type { TeamGroup, TeamMember, TeamRun } from "./types";

type TeamIdentity = Pick<TeamRun, "groups" | "members">;

const GROUP_COLORS = 8;

/** The group ID that stands for the lead in a chart legend. */
export const LEAD_GROUP_ID = "lead";

/** The color of a group stands for all of its members. The lead has the brand color. */
export function groupColor(run: Pick<TeamRun, "groups">, groupId: string | undefined): string {
  if (groupId === LEAD_GROUP_ID) return "var(--color-brand)";
  const index = run.groups.findIndex(group => group.id === groupId);
  return index < 0
    ? "var(--color-group-quiet)"
    : `var(--color-group-${(index % GROUP_COLORS) + 1})`;
}

export function memberColor(run: TeamIdentity, name: string): string {
  const member = memberOf(run, name);
  return groupColor(run, member?.role === "lead" ? LEAD_GROUP_ID : member?.groupId);
}

/** The same colors as color names of the run charts. */
export function groupChartColor(
  run: Pick<TeamRun, "groups">,
  groupId: string | undefined
): RunChartColor {
  if (groupId === LEAD_GROUP_ID) return "brand";
  const index = run.groups.findIndex(group => group.id === groupId);
  return index < 0 ? "quiet" : runChartGroupColor(index);
}

export function memberChartColor(run: TeamIdentity, name: string): RunChartColor {
  const member = memberOf(run, name);
  return groupChartColor(run, member?.role === "lead" ? LEAD_GROUP_ID : member?.groupId);
}

export function memberOf(run: Pick<TeamRun, "members">, name: string): TeamMember | undefined {
  return run.members.find(member => member.name === name);
}

export function groupOf(
  run: Pick<TeamRun, "groups">,
  groupId: string | undefined
): TeamGroup | undefined {
  return run.groups.find(group => group.id === groupId);
}

/** The members that have a task. The lead has none. */
export function taskMembers(run: Pick<TeamRun, "members">): readonly TeamMember[] {
  return run.members.filter(member => member.role === "member");
}
