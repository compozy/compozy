/** The words that say what a character shows, for people who do not see the picture. */
import { SPECIES_NAME } from "../characters/poses";
import type { FleetSession, FleetSessionState, FleetSnapshot } from "../contract";
import { childrenOf, originOf } from "../data/selectors";
import { groupKindOf } from "../layout/ids";
import { checkWords, nextCheckWords, restWord } from "./always-on";
import { computerOf, UNKNOWN_PARENT, type SceneSeat } from "./scene";

export const STATE_WORD: Readonly<Record<FleetSessionState, string>> = {
  working: "Working",
  needs_you: "Needs you",
  waiting: "Waiting",
  done: "Finished",
  failed: "Failed",
  idle: "Idle",
  asleep: "Last known state",
};

/** The word for a state. Without a connection it is the last known one. */
export function stateWord(session: FleetSession, online: boolean): string {
  return (online ? restWord(session) : null) ?? STATE_WORD[session.state];
}

/** The state and what the session does, for an always-on agent with its next check. */
function stateWords(session: FleetSession, online: boolean): readonly (string | null)[] {
  const word = stateWord(session, online);
  if (!session.alwaysOn || !online) return [`${word}: ${session.question ?? session.activity}`];
  if (session.alwaysOn.pausedReason) return [nextCheckWords(session)];
  const rests = checkWords(session) !== null && !session.alwaysOn.checking;
  return [
    rests ? word : `${word}: ${session.question ?? session.activity}`,
    nextCheckWords(session),
  ];
}

export function originWords(snapshot: FleetSnapshot, seat: SceneSeat): string | null {
  const origin = originOf(snapshot, seat.session);
  if (origin.kind === "unknown") return UNKNOWN_PARENT;
  if (origin.kind === "here") return `Started by ${origin.parent.title}`;
  if (origin.kind === "elsewhere") {
    const place = origin.computer ? ` on ${origin.computer.name}` : "";
    return `Started by ${origin.parent.title}${place}`;
  }
  return null;
}

export function seatLabel(snapshot: FleetSnapshot, seat: SceneSeat): string {
  const computer = computerOf(snapshot, seat);
  if (seat.seat.kind === "group") {
    const count = seat.seat.sessionIds.length;
    const what = groupKindOf(seat.id) === "done" ? "finished sessions" : "more sessions";
    return `Show ${count} ${what} on ${computer?.name ?? "this computer"}`;
  }
  const { session } = seat;
  const children = childrenOf(snapshot, session.id).length;
  const parts = [
    session.title,
    SPECIES_NAME[session.species],
    session.alwaysOn ? "Always-on agent" : null,
    ...stateWords(session, computer?.link === "online"),
    children > 0 ? `Leads ${children} ${children === 1 ? "session" : "sessions"}` : null,
    originWords(snapshot, seat),
    computer ? `On ${computer.name}` : null,
  ];
  return parts.flatMap(part => (part ? [/[.?!]$/.test(part) ? part : `${part}.`] : [])).join(" ");
}
