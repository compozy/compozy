import type {
  TeamAttention,
  TeamGroup,
  TeamImage,
  TeamPauseCause,
  TeamResult,
  TeamRun,
  TeamRunState,
  TeamSpan,
} from "../../lib/team-run/types";
import type { TeamDelivery } from "../../lib/team-run/overview-types";
import type { TeamTabInfo } from "../../lib/team-run/tab-types";
import type { PanelAction } from "../../types";
import {
  MINUTE,
  TEAM_GROUPS,
  TEAM_LEAD,
  TEAM_NOW,
  toTeamMember,
  toTeamSpans,
  type FixtureMember,
} from "./members";

export const TEAM_SWARM_ID = "sw_browser";

/** An action of the Swarm program. The fixture host does not send it. */
export function teamAction(
  name: string,
  label: string,
  rest: Partial<PanelAction> = {}
): PanelAction {
  return {
    id: `${TEAM_SWARM_ID}-${name}`,
    label,
    tool: `ext__swarm__${name}`,
    input: { swarm_id: TEAM_SWARM_ID },
    ...rest,
  };
}

export interface FixtureRun {
  title?: string;
  state?: TeamRunState;
  pauseCause?: TeamPauseCause;
  /** Minutes from the start to now, or to the end of a finished run. */
  length: number;
  /** Minutes from the end of a finished run to now. */
  ago?: number;
  groups?: readonly TeamGroup[];
  members: readonly FixtureMember[];
  lead?: Partial<FixtureMember>;
  attention?: readonly TeamAttention[];
  tokens: number;
  limit: number | null;
  /** A member has no token report. */
  partial?: boolean;
  delivery?: TeamDelivery;
  memberLimit?: number;
  unread?: boolean;
  images?: readonly TeamImage[];
  result?: (start: number) => TeamResult;
}

/** Overview counts the items of the program and the requests that the sessions of the members hold. */
function tabsOf(input: FixtureRun): readonly TeamTabInfo[] {
  const { attention = [], members, unread = false, result } = input;
  const left = result?.(0).left.filter(item => !item.handled).length;
  const asks = members.filter(member => member.state === "needs_you").length;
  const badge = left ?? asks + attention.length;
  return [
    {
      id: "overview",
      title: "Overview",
      status: "ready",
      badge: badge || undefined,
      unread: false,
    },
    { id: "activity", title: "Activity", status: "ready", unread: false },
    { id: "messages", title: "Conversation", status: "ready", unread },
    { id: "members", title: "Team", status: "ready", unread: false },
  ];
}

function lengthOf(spans: readonly TeamSpan[], kind: TeamSpan["kind"], edge: number): number {
  let total = 0;
  for (const span of spans) if (span.kind === kind) total += (span.to ?? edge) - span.from;
  return total;
}

/** The time between the first and the last period of each member that has no period. */
function idleOf(spans: readonly TeamSpan[], edge: number): number {
  const members = new Map<string, { from: number; to: number; used: number }>();
  for (const span of spans) {
    const to = span.to ?? edge;
    const seen = members.get(span.member) ?? { from: span.from, to, used: 0 };
    members.set(span.member, {
      from: Math.min(seen.from, span.from),
      to: Math.max(seen.to, to),
      used: seen.used + to - span.from,
    });
  }
  let total = 0;
  for (const { from, to, used } of members.values()) total += Math.max(0, to - from - used);
  return total;
}

/** One complete run from a short description. */
export function buildTeamRun(input: FixtureRun): TeamRun {
  const { state = "open", length, ago = 0, members, groups = TEAM_GROUPS, images = [] } = input;
  const end = TEAM_NOW - ago * MINUTE;
  const start = end - length * MINUTE;
  const finished = state === "finished";
  const roster = [{ ...TEAM_LEAD, ...input.lead }, ...members];
  const spans = roster.flatMap(member => toTeamSpans(member, start));
  const lanes = roster.map(member => ({
    id: member.name,
    title: member.name,
    groupId: member.groupId,
    sessionId: `sess-${member.name}`,
    left: false,
  }));
  const run = { from: start, to: end, lanes, spans, marks: [] };
  const waits = members.flatMap(member =>
    member.waitingFor
      ? [{ from: member.name, to: member.waitingFor, since: start + member.since * MINUTE }]
      : []
  );
  const work = lengthOf(spans, "work", end);
  const waiting = lengthOf(spans, "wait", end) + lengthOf(spans, "needs_you", end);
  return {
    id: TEAM_SWARM_ID,
    title: input.title ?? "Better browser inside the app",
    state,
    pauseCause: input.pauseCause,
    objective: "Make the built-in browser sharp, fast and easy to share with an agent.",
    startedAt: start,
    endedAt: finished ? end : undefined,
    tasks: {
      total: members.length,
      finished: members.filter(member => member.state === "finished").length,
      closed: members.filter(member => member.state === "closed").length,
    },
    groups,
    members: roster.map(member => toTeamMember(member, start)),
    attention: input.attention ?? [],
    usage: { tokens: input.tokens, limit: input.limit, partial: input.partial },
    delivery: input.delivery,
    memberLimit: input.memberLimit ?? 12,
    controls: finished
      ? undefined
      : {
          pause: state === "paused" ? undefined : teamAction("pause", "Pause"),
          resume: input.pauseCause === "manual" ? teamAction("resume", "Resume") : undefined,
          finish: teamAction("finish", "Finish the swarm"),
          other: [],
        },
    earlier: [
      { id: TEAM_SWARM_ID, title: input.title ?? "Better browser inside the app" },
      { id: "sw_3p9x1", title: "Auth token rotation" },
      { id: "sw_1m4b8", title: "Search index rebuild" },
    ],
    result: input.result?.(start),
    tabs: tabsOf(input),
    overview: {
      tiles: {
        waiting: waits.length,
        workTime: work,
        tokens: input.tokens,
        images: images.length,
      },
      run,
      timeSplit: {
        work,
        waiting,
        idle: idleOf(spans, end),
      },
      waits,
      images,
      askSessions: [],
      tokens: finished
        ? roster.map(member => ({
            member: member.name,
            groupId: member.groupId,
            model: member.model,
            state: member.state,
            tokens: member.tokens,
          }))
        : undefined,
    },
    team: { run, waits },
  };
}
