/** The words that say what a character shows, for people who do not see the picture. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/fleet_stage";

import { isSingular } from "@/lib/plural";

import type { FleetSession, FleetSessionState, FleetSnapshot, Seat, Species } from "../contract";
import { groupKindOf, ownerIdOf, seatOwnerOf } from "../layout/ids";
import { childrenOf, computerById, originOf, sessionById, tally } from "../lib/selectors";
import { checkWords, nextCheckWords, restWord } from "./always-on";
import type { SceneSeat } from "./scene";

const STATE_WORD: Readonly<Record<FleetSessionState, (locale: Locale) => string>> = {
  working: locale => m.fleet_stage_working({}, { locale }),
  needs_you: locale => m.fleet_stage_needs_you({}, { locale }),
  waiting: locale => m.fleet_stage_waiting({}, { locale }),
  done: locale => m.fleet_stage_finished({}, { locale }),
  failed: locale => m.fleet_stage_failed({}, { locale }),
  idle: locale => m.fleet_stage_idle({}, { locale }),
  asleep: locale => m.fleet_stage_last_known_state({}, { locale }),
};

export const stateWord = (state: FleetSessionState, locale: Locale): string =>
  STATE_WORD[state](locale);

/** What the drawn character stands for, when no agent name came. Product names stay the same in every language. */
const AGENT_NAME: Readonly<Record<Exclude<Species, "visitor">, string>> = {
  robot: "Claude",
  monster: "Codex",
  worker: "Gemini",
};

function agentWords({ agentName, species }: FleetSession, locale: Locale): string {
  if (agentName) return agentName;
  return species === "visitor" ? m.fleet_stage_other_agent({}, { locale }) : AGENT_NAME[species];
}

/** The state and what the session does, for an always-on agent with its next check. */
function stateWords(
  session: FleetSession,
  online: boolean,
  locale: Locale
): readonly (string | null)[] {
  const state = (online ? restWord(session, locale) : null) ?? stateWord(session.state, locale);
  const activity = session.question ?? session.activity;
  const full = activity ? m.fleet_stage_state_and_activity({ state, activity }, { locale }) : state;
  if (!session.alwaysOn || !online) return [full];
  const next = nextCheckWords(session, locale);
  if (session.alwaysOn.pausedReason) return [next];
  const rests = checkWords(session, locale) !== null && !session.alwaysOn.checking;
  return [rests ? state : full, next];
}

function originWords(
  snapshot: FleetSnapshot,
  session: FleetSession,
  locale: Locale
): string | null {
  const origin = originOf(snapshot, session);
  if (origin.kind === "owner") return null;
  if (origin.kind === "unknown") return m.fleet_stage_started_elsewhere({}, { locale });
  const { title } = origin.parent;
  if (origin.kind === "here" || !origin.computer) {
    return m.fleet_stage_started_by({ title }, { locale });
  }
  return m.fleet_stage_started_by_on({ title, computer: origin.computer.name }, { locale });
}

/** The number on a group. A quiet team can have idle sessions, and only the finished ones count. */
export function groupCount(snapshot: FleetSnapshot, { id, sessionIds }: Seat): number {
  if (groupKindOf(id) !== "done") return sessionIds.length;
  const { done } = tally(sessionIds.flatMap(item => sessionById(snapshot, item) ?? []));
  return done || sessionIds.length;
}

/** Who leads the crowd that `session` stands in, on this computer or on another one. */
export function teamLeaderOf(
  snapshot: FleetSnapshot,
  { parentSeatId }: Seat,
  session: FleetSession
): FleetSession | null {
  const ownerId = parentSeatId === null ? null : seatOwnerOf(parentSeatId);
  let leader = sessionById(snapshot, session.parentId ?? "");
  while (leader && ownerId !== null && ownerIdOf(leader) !== ownerId) {
    leader = sessionById(snapshot, leader.parentId ?? "");
  }
  return leader;
}

/** The name under a group of folded sessions. */
export function groupName(seat: Seat, locale: Locale, count: number): string {
  const one = isSingular(count, locale);
  const kind = groupKindOf(seat.id);
  if (kind === "team") {
    return one
      ? m.fleet_stage_team_one({ count }, { locale })
      : m.fleet_stage_team_other({ count }, { locale });
  }
  if (kind === "rest") return m.fleet_stage_group_resting({ count }, { locale });
  if (kind === "done") {
    return one
      ? m.fleet_stage_group_finished_one({ count }, { locale })
      : m.fleet_stage_group_finished_other({ count }, { locale });
  }
  return one
    ? m.fleet_stage_group_more_one({ count }, { locale })
    : m.fleet_stage_group_more_other({ count }, { locale });
}

/** The finished sessions of a computer that the map did not load. */
export function moreFinishedWords(count: number, locale: Locale): string {
  return isSingular(count, locale)
    ? m.fleet_stage_more_finished_one({ count }, { locale })
    : m.fleet_stage_more_finished_other({ count }, { locale });
}

interface GroupWords {
  count: number;
  computer: string;
  /** The title of the leader of a team, when the map has it. */
  title?: string;
}

function groupLabel(seat: Seat, { count, computer, title }: GroupWords, locale: Locale): string {
  const one = isSingular(count, locale);
  const kind = groupKindOf(seat.id);
  if (kind === "team" && title) {
    return one
      ? m.fleet_stage_show_team_of_one({ title, count, computer }, { locale })
      : m.fleet_stage_show_team_of_other({ title, count, computer }, { locale });
  }
  if (kind === "team") {
    return one
      ? m.fleet_stage_show_team_one({ count, computer }, { locale })
      : m.fleet_stage_show_team_other({ count, computer }, { locale });
  }
  if (kind === "rest") return m.fleet_stage_show_resting({ count, computer }, { locale });
  if (kind === "done") {
    return one
      ? m.fleet_stage_show_finished_one({ count, computer }, { locale })
      : m.fleet_stage_show_finished_other({ count, computer }, { locale });
  }
  return one
    ? m.fleet_stage_show_more_one({ count, computer }, { locale })
    : m.fleet_stage_show_more_other({ count, computer }, { locale });
}

function leadsWords(count: number, locale: Locale): string | null {
  if (count === 0) return null;
  return isSingular(count, locale)
    ? m.fleet_stage_leads_one({ count }, { locale })
    : m.fleet_stage_leads_other({ count }, { locale });
}

/** The accessible name of a character: its title, agent, state, family and computer. */
export function seatLabel(snapshot: FleetSnapshot, seat: SceneSeat, locale: Locale): string {
  const computer = computerById(snapshot, seat.computerId)?.name ?? seat.computerId;
  if (seat.seat.kind === "group") {
    const title = teamLeaderOf(snapshot, seat.seat, seat.session)?.title;
    return groupLabel(
      seat.seat,
      { count: groupCount(snapshot, seat.seat), computer, title },
      locale
    );
  }
  const { session } = seat;
  const parts = [
    session.title,
    agentWords(session, locale),
    session.alwaysOn ? m.fleet_stage_always_on_agent({}, { locale }) : null,
    ...stateWords(session, seat.online, locale),
    leadsWords(childrenOf(snapshot, session.id).length, locale),
    originWords(snapshot, session, locale),
    m.fleet_stage_on_computer({ computer }, { locale }),
  ];
  return parts.flatMap(part => (part ? [/[.?!…]$/.test(part) ? part : `${part}.`] : [])).join(" ");
}

/** The accessible name of a place. */
export function placeName(name: string, count: number, locale: Locale): string {
  return isSingular(count, locale)
    ? m.fleet_stage_place_one({ name, count }, { locale })
    : m.fleet_stage_place_other({ name, count }, { locale });
}
