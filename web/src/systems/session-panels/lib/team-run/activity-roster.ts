/**
 * The members as the newest frame of Activity tells them. Only Overview, Conversation and Team send the
 * roster, so the roster in this tab can be older than the turns.
 */
import type { HeldEntries } from "./activity-entries";
import { LEAD_GROUP_ID } from "./identity";
import type { TeamLane, TeamMember, TeamRun, TeamSpan, WorkState } from "./types";

type Entries = Pick<HeldEntries, "lanes" | "spans">;

/** The last turn of each lane. */
function lastTurns(spans: readonly TeamSpan[]): ReadonlyMap<string, TeamSpan> {
  return new Map(
    spans.flatMap(span => (span.kind === "work" ? [[span.member, span] as const] : []))
  );
}

/** The token rows have the state of each member that worked. Other members have only their lane. */
function stateOf(
  lane: TeamLane,
  held: WorkState | undefined,
  row: WorkState | undefined,
  turn: TeamSpan | undefined
): WorkState {
  if (lane.left) return lane.reported ? "finished" : "closed";
  if (row) return row;
  if (turn?.to === null) return "working";
  if (held && held !== "working") return held;
  return turn ? "idle" : (held ?? "ready");
}

/** The same name with another session is another participant. */
function isSame(member: TeamMember, lane: TeamLane): boolean {
  return !member.sessionId || !lane.sessionId || member.sessionId === lane.sessionId;
}

function memberOf(lane: TeamLane, state: WorkState, part: string | undefined): TeamMember {
  const lead = lane.id === LEAD_GROUP_ID || lane.groupId === LEAD_GROUP_ID;
  return {
    name: lane.id,
    role: lead ? "lead" : "member",
    groupId: lead ? undefined : lane.groupId,
    state,
    task: "",
    sessionId: lane.sessionId,
    part,
    actions: [],
  };
}

/** The headline, the wait and the cause belong to the state, so a new state drops them. */
function withState(member: TeamMember, state: WorkState, turn: TeamSpan | undefined): TeamMember {
  if (member.state === state) return member;
  const since = state === "working" ? turn?.from : undefined;
  return { ...member, state, since, headline: undefined, waitingFor: undefined, cause: undefined };
}

/** The run with its current members. A tab that waits for its content is not newer than the roster. */
export function withCurrentMembers(run: TeamRun, { lanes, spans }: Entries): TeamRun {
  const ready = run.tabs.some(tab => tab.id === "activity" && tab.status === "ready");
  if (!ready) return run;
  const turns = lastTurns(spans);
  const rows = new Map((run.activity?.tokens ?? []).map(row => [row.member, row.state]));
  const members = new Map(run.members.map(member => [member.name, member]));
  for (const lane of lanes) {
    const known = members.get(lane.id);
    const held = known && isSame(known, lane) ? known : undefined;
    const turn = turns.get(lane.id);
    const state = stateOf(lane, held?.state, rows.get(lane.id), turn);
    // The reference of the member view has only the name, so a new session keeps it.
    const member = held ? withState(held, state, turn) : memberOf(lane, state, known?.part);
    // Without the roster, the end of the last turn is the last known moment of a member that left.
    const leftAt = member.leftAt ?? (lane.left ? (turn?.to ?? undefined) : undefined);
    members.set(lane.id, { ...member, leftAt });
  }
  return { ...run, members: [...members.values()] };
}
