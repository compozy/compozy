/** The order of the Team tab: groups as the lead planned them, and what needs a look goes first. */
import { taskMembers } from "./identity";
import type { TeamGroup, TeamMember, TeamRun, WorkState } from "./types";
import { isOver, WORK_STATE_ORDER } from "./work-state";

/** A member with a card, and the helpers that it added. */
export interface TeamBranch {
  member: TeamMember;
  helpers: readonly TeamMember[];
}

export interface TeamSection {
  /** `undefined` holds the members without a group. They come last. */
  group: TeamGroup | undefined;
  /** Members with something live to show. */
  active: readonly TeamBranch[];
  /** Members without a first turn. */
  ready: readonly TeamMember[];
  /** Finished, or closed without a report. They are behind a fold. */
  over: readonly TeamMember[];
  /** All of them, in reading order. */
  members: readonly TeamMember[];
}

const RANK = new Map<WorkState, number>(WORK_STATE_ORDER.map((state, index) => [state, index]));

function byState(left: TeamMember, right: TeamMember): number {
  return (RANK.get(left.state) ?? 0) - (RANK.get(right.state) ?? 0);
}

function hasCard(member: TeamMember): boolean {
  return !isOver(member) && member.state !== "ready";
}

/** The card that shows a helper: its parent, or the first card above a parent that is a helper. */
function hostOf(member: TeamMember, byName: ReadonlyMap<string, TeamMember>) {
  const seen = new Set([member.name]);
  let host: TeamMember | undefined;
  let next = member.parent;
  while (next !== undefined && !seen.has(next)) {
    seen.add(next);
    const parent = byName.get(next);
    if (!parent || !hasCard(parent)) break;
    host = parent;
    next = parent.parent;
  }
  return host;
}

export function teamSections(run: Pick<TeamRun, "groups" | "members">): readonly TeamSection[] {
  const byName = new Map(taskMembers(run).map(member => [member.name, member]));
  const known = new Set(run.groups.map(group => group.id));
  const members = [...byName.values()].sort(byState);
  const helpers = new Map<string, TeamMember[]>();
  const placed = new Map<string | undefined, TeamMember[]>();
  for (const member of members) {
    const host = isOver(member) ? undefined : hostOf(member, byName);
    if (host) {
      helpers.set(host.name, [...(helpers.get(host.name) ?? []), member]);
      continue;
    }
    // A helper without a group belongs to the group of the member that added it.
    const groupId = member.groupId ?? (member.parent && byName.get(member.parent)?.groupId);
    const id = groupId && known.has(groupId) ? groupId : undefined;
    placed.set(id, [...(placed.get(id) ?? []), member]);
  }
  return [...run.groups, undefined].flatMap(group => {
    const own = placed.get(group?.id);
    if (!own) return [];
    const active = own.flatMap(member =>
      hasCard(member) ? [{ member, helpers: helpers.get(member.name) ?? [] }] : []
    );
    const ready = own.filter(member => member.state === "ready");
    const over = own.filter(isOver);
    return {
      group,
      active,
      ready,
      over,
      members: [
        ...active.flatMap(({ member, helpers: added }) => [member, ...added]),
        ...ready,
        ...over,
      ],
    };
  });
}
