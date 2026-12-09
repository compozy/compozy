/**
 * Shared selectors over Swarm fixtures so every lane derives identical counts,
 * summaries, waiting chains, and filtered views from one source of truth.
 */
import type {
  SwarmAssignment,
  SwarmCounts,
  SwarmGroup,
  SwarmMember,
  SwarmMemberState,
  SwarmMessage,
  SwarmSnapshot,
} from "../model";

export function selectLiveMembers(members: readonly SwarmMember[]): SwarmMember[] {
  return members.filter(member => !member.retired);
}

export function selectRetiredMembers(members: readonly SwarmMember[]): SwarmMember[] {
  return members.filter(member => member.retired);
}

export function selectHelpersOf(
  members: readonly SwarmMember[],
  parentName: string
): SwarmMember[] {
  return members.filter(member => member.helperOf === parentName);
}

export function selectMembersByState(
  members: readonly SwarmMember[],
  state: SwarmMemberState
): SwarmMember[] {
  return members.filter(member => member.state === state);
}

export type HeaderMemberBucket = "needs_you" | "failed" | "working" | "waiting" | "standing_by";

export function memberHeaderBucket(member: SwarmMember): HeaderMemberBucket {
  if (member.state === "needs_answer" || member.state === "needs_approval") return "needs_you";
  if (member.state === "failed" || member.state === "stuck") return "failed";
  if (member.state === "working" || member.state === "starting") return "working";
  if (member.state === "waiting_on") return "waiting";
  return "standing_by";
}

/**
 * Computes every header, roster, toggle, and rail count directly from members, assignments,
 * and attention items.
 *
 * Agreement rule:
 * - `membersNeedYou` counts live members in `needs_answer` or `needs_approval`. It feeds the
 *   sessions rail summary ("{n} members · {m} need you"), the rail footer, and the header legend
 *   so all three always agree.
 * - `needsOperator` counts open items in `swarm.attention` (which may also include swarm-level
 *   items such as stall, spend limit, or failed add). It feeds the window head toggle count and
 *   the Overview "Needs you" queue heading.
 */
export function selectCounts(
  snapshot: Pick<SwarmSnapshot, "members" | "assignments" | "attention">
): SwarmCounts {
  let live = 0;
  let working = 0;
  let waiting = 0;
  let standingBy = 0;
  let membersNeedYou = 0;
  let failed = 0;
  let starting = 0;
  let retired = 0;
  let helpers = 0;
  for (const member of snapshot.members) {
    if (member.retired) {
      retired += 1;
      continue;
    }
    live += 1;
    if (member.role === "helper") helpers += 1;
    if (member.state === "needs_answer" || member.state === "needs_approval") membersNeedYou += 1;
    else if (member.state === "working") working += 1;
    else if (member.state === "waiting_on") waiting += 1;
    else if (member.state === "standing_by") standingBy += 1;
    else if (member.state === "failed" || member.state === "stuck") failed += 1;
    else if (member.state === "starting") starting += 1;
  }
  const openAttention = snapshot.attention.filter(item => item.status !== "answered").length;
  const assignmentsFinished = snapshot.assignments.filter(a => a.state === "finished").length;
  return {
    live,
    working,
    waiting,
    standingBy,
    membersNeedYou,
    needsOperator: openAttention,
    failed,
    starting,
    retired,
    helpers,
    assignmentsFinished,
    assignmentsTotal: snapshot.assignments.length,
  };
}

/**
 * Lead row trailing summary in the session list (S5, `_uiux.md` §S5 & AffectUI `agent-fleet-clean`):
 * "{n} members · {m} need you" counts live members in the needs-you state (`membersNeedYou`),
 * matching the header legend and rail footer. The window head toggle counts `needsOperator`
 * (all open attention items). Urgency order: needs you, failed, working.
 */
export function selectLeadRowSummary(counts: SwarmCounts): string {
  if (counts.live === 0) return "No live members";
  const base = counts.live === 1 ? "1 member" : `${counts.live} members`;
  if (counts.membersNeedYou > 0) {
    const verb = counts.membersNeedYou === 1 ? "needs you" : "need you";
    return `${base} · ${counts.membersNeedYou} ${verb}`;
  }
  if (counts.failed > 0) return `${base} · ${counts.failed} failed`;
  const activeWorking = counts.working + counts.starting;
  if (activeWorking > 0) return `${base} · ${activeWorking} working`;
  return base;
}

export function selectUnreadCount(
  messages: readonly SwarmMessage[],
  unreadFrom?: number
): number {
  if (unreadFrom === undefined) return 0;
  return messages.filter(message => message.seq >= unreadFrom).length;
}

export function selectMessagesByMember(
  messages: readonly SwarmMessage[],
  memberName: string
): SwarmMessage[] {
  return messages.filter(
    message =>
      message.author.name === memberName ||
      message.recipients.includes(memberName) ||
      message.mentions.includes(memberName)
  );
}

export function selectMessagesBetween(
  messages: readonly SwarmMessage[],
  first: string,
  second: string
): SwarmMessage[] {
  return messages.filter(
    message =>
      (message.author.name === first &&
        (message.recipients.includes(second) || message.mentions.includes(second))) ||
      (message.author.name === second &&
        (message.recipients.includes(first) || message.mentions.includes(first)))
  );
}

export function selectMessagesMentioning(
  messages: readonly SwarmMessage[],
  target: string
): SwarmMessage[] {
  return messages.filter(
    message =>
      message.kind !== "system" &&
      (message.mentions.includes(target) || message.recipients.includes(target))
  );
}

export interface WaitingChainRow {
  id: string;
  waiter: SwarmMember;
  blocker: SwarmMember;
  /** How many downstream members unblock once the blocker finishes. */
  unblocksCount: number;
  chainDepth: number;
}

/** Derives waiting chains ("api waits on schema", and transitive chains of 3+). */
export function selectWaitingChains(members: readonly SwarmMember[]): WaitingChainRow[] {
  const byName = new Map(members.map(member => [member.name, member]));
  const waiters = members.filter(
    member => !member.retired && member.state === "waiting_on" && member.waitingOn
  );
  const downstreamCounts = new Map<string, number>();
  for (const waiter of waiters) {
    const visited = new Set<string>([waiter.name]);
    let cursor = waiter.waitingOn;
    while (cursor && !visited.has(cursor)) {
      visited.add(cursor);
      downstreamCounts.set(cursor, (downstreamCounts.get(cursor) ?? 0) + 1);
      cursor = byName.get(cursor)?.waitingOn;
    }
  }
  return waiters.flatMap(waiter => {
    const blocker = waiter.waitingOn ? byName.get(waiter.waitingOn) : undefined;
    if (!blocker) return [];
    let depth = 1;
    let cursor = blocker.waitingOn;
    const seen = new Set<string>([waiter.name, blocker.name]);
    while (cursor && !seen.has(cursor)) {
      seen.add(cursor);
      depth += 1;
      cursor = byName.get(cursor)?.waitingOn;
    }
    return [
      {
        id: `wait-${waiter.name}-${blocker.name}`,
        waiter,
        blocker,
        unblocksCount: downstreamCounts.get(blocker.name) ?? 1,
        chainDepth: depth,
      },
    ];
  });
}

export interface GroupedAssignments {
  group: SwarmGroup;
  assignments: SwarmAssignment[];
  finishedCount: number;
  openCount: number;
  needsCount: number;
  failedCount: number;
}

export function selectAssignmentsByGroup(
  groups: readonly SwarmGroup[],
  assignments: readonly SwarmAssignment[]
): GroupedAssignments[] {
  return groups.map(group => {
    const rows = assignments.filter(assignment => assignment.groupId === group.id);
    return {
      group,
      assignments: rows,
      finishedCount: rows.filter(a => a.state === "finished").length,
      openCount: rows.filter(a => a.state === "open" || a.state === "waiting").length,
      needsCount: rows.filter(a => a.state === "needs_you").length,
      failedCount: rows.filter(a => a.state === "failed").length,
    };
  });
}
