/**
 * The picture of the fleet from the reads that the web already has. It is a pure function: the
 * same reads at the same time give the same snapshot, and nothing here keeps a second copy.
 */
import { LOCAL_COMPUTER_ID, normalizeComputerId } from "@/lib/computer-scope";
import type { SessionPayload } from "@/systems/session";

import type { FleetMessage, FleetSession, FleetSnapshot } from "../contract";
import { fleetSessionKey } from "./fleet-keys";
import { MESSAGE_WINDOW_SECONDS } from "./selectors";
import { AgentsOfComputer, agentsWithoutRow } from "./snapshot-agents";
import { fleetComputerOf } from "./snapshot-computers";
import type { FleetComputerRead, FleetSnapshotInput } from "./snapshot-input";
import { fleetSessionOf } from "./snapshot-sessions";

const SECOND_MS = 1_000;

/** The rows of each computer, each session one time. */
function rowsByComputer(
  rows: readonly SessionPayload[]
): ReadonlyMap<string, ReadonlyMap<string, SessionPayload>> {
  const byComputer = new Map<string, Map<string, SessionPayload>>();
  for (const row of rows) {
    const computerId = normalizeComputerId(row.computerId);
    const known = byComputer.get(computerId) ?? new Map<string, SessionPayload>();
    byComputer.set(computerId, known);
    // The same session can come as a match and as the context of another one. The match counts.
    const same = known.get(row.id);
    if (!same || (same.listContext && !row.listContext)) known.set(row.id, row);
  }
  return byComputer;
}

type ComputerOf = (recordId: string | undefined) => string;

/** A record names this computer by its account id. The web calls it `local`. */
function computerNames(reads: readonly FleetComputerRead[]): ComputerOf {
  const local = reads.find(({ computer }) => computer.id === LOCAL_COMPUTER_ID);
  const accountId = local?.machine?.id;
  return recordId =>
    recordId && recordId === accountId ? LOCAL_COMPUTER_ID : normalizeComputerId(recordId);
}

function messagesOf(
  { computer, messages }: FleetComputerRead,
  computerOf: ComputerOf,
  drawn: ReadonlySet<string>,
  nowMs: number
): readonly FleetMessage[] {
  return messages.flatMap((item): FleetMessage[] => {
    // A hidden sender and a device have no session, so no line can start there.
    if (!item.from.session_id) return [];
    const age = (nowMs - Date.parse(item.created_at)) / SECOND_MS;
    // Another computer can have a clock that is a little ahead.
    const ageSeconds = Math.max(0, Math.round(age));
    if (Number.isNaN(age) || ageSeconds > MESSAGE_WINDOW_SECONDS) return [];
    const sender = item.from.computer_id ? computerOf(item.from.computer_id) : computer.id;
    const from = fleetSessionKey(sender, item.from.session_id);
    const to = fleetSessionKey(computer.id, item.to.session_id);
    if (!drawn.has(from) || !drawn.has(to)) return [];
    return [{ id: fleetSessionKey(computer.id, item.id), from, to, kind: item.kind, ageSeconds }];
  });
}

/** A leader that a filter, a page or another computer keeps out of the picture. */
function withKnownParent(session: FleetSession, drawn: ReadonlySet<string>): FleetSession {
  const { parentId, id } = session;
  if (parentId === null) return session;
  if (parentId === id) return { ...session, parentId: null };
  return drawn.has(parentId) ? session : { ...session, parentHidden: true };
}

function statusOf({ status, computers, sessions }: FleetSnapshotInput): FleetSnapshot["status"] {
  if (status !== "ready") return status;
  const local = computers.find(({ computer }) => computer.id === LOCAL_COMPUTER_ID);
  return local?.catalog === "loading" && sessions.length === 0 ? "loading" : "ready";
}

export function buildFleetSnapshot(input: FleetSnapshotInput): FleetSnapshot {
  const { computers: reads, filter, nowMs, locale } = input;
  const clock = { nowMs, locale };
  const rows = rowsByComputer(input.sessions);
  const computerOf = computerNames(reads);
  const places = reads.map(read => {
    const computerId = read.computer.id;
    const known = [...(rows.get(computerId)?.values() ?? [])];
    const computer = fleetComputerOf(read, known.length > 0);
    const online = computer.link === "online";
    const agents = new AgentsOfComputer(read.instances);
    const place = {
      computerId,
      online,
      projects: new Map(read.workspaces.map(({ id, name }) => [id, name])),
      computerOf,
      agentLabelOf: read.agentLabelOf,
    };
    // A context row did not match the filter. The list shows it for its children, the map does not.
    const shown = known.filter(row => !row.listContext);
    const hidden = new Set(known.flatMap(row => (row.listContext ? [row.id] : [])));
    const sessions = shown.map(row => fleetSessionOf(row, agents.claim(row), place, clock));
    const others = agentsWithoutRow(agents, read, online, filter, hidden, clock);
    return { computer, sessions: [...sessions, ...others] };
  });
  const sessions = places.flatMap(place => place.sessions);
  const drawn = new Set(sessions.map(session => session.id));
  return {
    computers: places.map(place => place.computer),
    sessions: sessions.map(session => withKnownParent(session, drawn)),
    messages: reads.flatMap(read => messagesOf(read, computerOf, drawn, nowMs)),
    status: statusOf(input),
  };
}
