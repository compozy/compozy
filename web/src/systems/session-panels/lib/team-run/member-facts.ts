/** What the member view reads from the roster, the part and the run. */
import type { SessionTraceRange } from "../session-trace-options";
import type { TeamMemberDetail } from "./part-types";
import type { TeamMessage } from "./conversation-types";
import type { TeamAttention, TeamCause, TeamMember, TeamRun, TeamWait } from "./types";
import { isOver } from "./work-state";

/** The messages in the side column. The Conversation tab has all of them. */
const SAID_LIMIT = 3;

/** The part has the newest row. The provider comes from the roster only. */
export function mergedMember(member: TeamMember, detail: TeamMemberDetail | undefined): TeamMember {
  if (!detail) return member;
  return {
    ...detail.member,
    provider: detail.member.provider ?? member.provider,
    part: detail.member.part ?? member.part,
  };
}

/** A stop by a person or by the lead is no alert, and a provider limit stays after a mark. */
const NOT_MARKABLE: ReadonlySet<TeamCause["code"] | undefined> = new Set([
  "stopped_by_you",
  "stopped_by_lead",
  "rate_limited",
]);

/** The member has a request or a failure that nobody saw yet, so Mark seen can clear it. */
export function hasAttentionToMark({ state, cause }: TeamMember): boolean {
  return state === "needs_you" || (state === "failed" && !NOT_MARKABLE.has(cause?.code));
}

/** The member is in the swarm, so a message or an action can still reach it. */
export function canReach(run: TeamRun, member: TeamMember): boolean {
  if (run.state === "finished") return false;
  return member.role === "lead" || !isOver(member) || member.actions.length > 0;
}

/**
 * The part of the session of a member that belongs to the run. A lead can use one session for many
 * runs, and the operator can use the session of a member that left. The earlier end counts.
 */
export function traceRange(
  run: Pick<TeamRun, "startedAt" | "endedAt">,
  member: Pick<TeamMember, "leftAt"> | undefined
): SessionTraceRange {
  const until = Math.min(run.endedAt ?? Infinity, member?.leftAt ?? Infinity);
  return {
    since: run.startedAt === undefined ? undefined : new Date(run.startedAt).toISOString(),
    until: until === Infinity ? undefined : new Date(until).toISOString(),
  };
}

export interface MemberNeeds {
  /** The stop of this member. The card of its state shows it. */
  stopped: TeamAttention | undefined;
  /** The other items, above everything else. */
  others: readonly TeamAttention[];
}

/** Before the part arrives, the list of Overview has the items of the member. */
export function memberNeeds(
  run: TeamRun,
  member: TeamMember,
  detail: TeamMemberDetail | undefined
): MemberNeeds {
  if (run.state === "finished") return { stopped: undefined, others: [] };
  const items = detail?.needs ?? run.attention.filter(item => item.member === member.name);
  const stopped =
    member.state === "failed" ? items.find(item => item.code === "member_stopped") : undefined;
  return { stopped, others: items.filter(item => item !== stopped) };
}

export function runWaits(run: TeamRun): readonly TeamWait[] {
  return run.state === "finished" ? [] : (run.team?.waits ?? run.overview?.waits ?? []);
}

/** The last messages that the member wrote, newest first. */
export function lastSaid(
  detail: TeamMemberDetail | undefined,
  name: string
): readonly TeamMessage[] {
  const own = detail?.messages.filter(message => message.from === name) ?? [];
  return own.slice(-SAID_LIMIT).reverse();
}
