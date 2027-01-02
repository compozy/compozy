import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_computers";

import { numberFormat } from "@/lib/number-format";
import { pluralForm } from "@/lib/plural";

import type { ComputerSessions } from "../sessions/list/session-list-model";
import { CACHED_ROWS } from "../sessions/list/session-list-entry";
import { rowState } from "../sessions/list/session-agent-rows";

/** Faces that fit beside a computer name on the smallest phone. */
const MAX_FACES = 3;

/** An agent of one project. Two projects can give one name to different agents. */
export interface WorkingAgent {
  workspaceId: string;
  agentName: string;
}

/** What the agents of one computer do, for its card. */
export interface ComputerActivity {
  /** False when the sessions are the last known ones. */
  live: boolean;
  working: number;
  needsYou: number;
  total: number;
  /** The computer has more sessions than the phone loaded. */
  more: boolean;
  /** More sessions work or need the user than the phone loaded. */
  moreActive: boolean;
  /** The agents that work now, each one once. */
  workingAgents: WorkingAgent[];
}

function summarize(entry: ComputerSessions): ComputerActivity {
  const { sessions, otherProfiles = [], live, nextCursor, moreActive = false } = entry;
  const agents = new Map<string, WorkingAgent>();
  let working = 0;
  let needsYou = 0;
  // A request of a profile that the list leaves out waits for the user all the same.
  for (const session of [...sessions, ...otherProfiles]) {
    const state = rowState(session);
    if (state.needsYou) needsYou += 1;
    if (state.glyph !== "running") continue;
    working += 1;
    const { workspace_id: workspaceId, agent_name: agentName } = session;
    agents.set(`${workspaceId}\n${agentName}`, { workspaceId, agentName });
  }
  return {
    live,
    working,
    needsYou,
    total: sessions.length,
    more: nextCursor !== null || (!live && sessions.length >= CACHED_ROWS),
    moreActive,
    workingAgents: live ? [...agents.values()].slice(0, MAX_FACES) : [],
  };
}

/** The activity by computer ID. A computer that gave no sessions yet has no entry. */
export function computerActivity(
  computers: readonly ComputerSessions[]
): ReadonlyMap<string, ComputerActivity> {
  return new Map(
    computers
      .filter(entry => entry.loaded !== false)
      .map(entry => [entry.computer.computer.id, summarize(entry)])
  );
}

type CountMessage = (inputs: { count: string }, options: { locale: Locale }) => string;

/** One count with its noun or verb. `minimum`: there can be more than the phone loaded. */
interface CountWords {
  one: CountMessage;
  other: CountMessage;
  minimum: CountMessage;
}

const SESSIONS: CountWords = {
  one: m.mobile_computers_sessions_one,
  other: m.mobile_computers_sessions_other,
  minimum: m.mobile_computers_sessions_minimum,
};
const WORKING: CountWords = {
  one: m.mobile_computers_working_one,
  other: m.mobile_computers_working_other,
  minimum: m.mobile_computers_working_minimum,
};
const NEED_YOU: CountWords = {
  one: m.mobile_computers_need_you_one,
  other: m.mobile_computers_need_you_other,
  minimum: m.mobile_computers_need_you_minimum,
};

function countText(words: CountWords, count: number, minimum: boolean, locale: Locale): string {
  const message = minimum ? words.minimum : words[pluralForm(count, locale)];
  return message({ count: numberFormat(locale).format(count) }, { locale });
}

/**
 * The one line of a computer card: "3 working · 1 needs you", or the number of sessions when
 * nothing happens. Old rows say nothing about the present, so they give only their number.
 */
export function activityLine(activity: ComputerActivity, locale: Locale): string {
  const { live, working, needsYou, total, more, moreActive } = activity;
  if (!live || working + needsYou === 0) {
    if (total === 0) return m.mobile_computers_no_sessions({}, { locale });
    return countText(SESSIONS, total, more, locale);
  }
  // The phone reads one page of the active sessions. When there are more, each count is a minimum.
  return [
    working > 0 && countText(WORKING, working, moreActive, locale),
    needsYou > 0 && countText(NEED_YOU, needsYou, moreActive, locale),
  ]
    .filter(Boolean)
    .join(" · ");
}
