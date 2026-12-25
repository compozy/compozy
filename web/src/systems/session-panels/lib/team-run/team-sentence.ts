/** The sentences of the Team tab. State makes them, never the text of an agent. */
import type { Locale } from "@compozy/i18n";
import * as overview from "@compozy/i18n/messages/swarm_overview";
import * as m from "@compozy/i18n/messages/swarm_team";

import { isSingular } from "@/lib/plural";

import { teamCauseText } from "./cause";
import { formatTeamDuration, formatTeamList } from "./format";
import { runLength } from "./run-facts";
import type { TeamMember, TeamRun, TeamWait, WorkState } from "./types";
import { countWorkStates, WORK_STATE_ORDER, memberStateLegend } from "./work-state";

/** The states that explain why a member does not work. */
const TOLD_STATES: readonly WorkState[] = ["needs_you", "failed", "waiting"];

/** One text for each state that has members, in the given order. */
function countTexts(
  members: readonly TeamMember[],
  states: readonly WorkState[],
  locale: Locale
): readonly string[] {
  const counts = countWorkStates(members);
  return states.flatMap(state => {
    const count = counts[state];
    return count > 0
      ? [`${count.toLocaleString(locale)} ${memberStateLegend(state, count, locale)}`]
      : [];
  });
}

function mostAtOnce(count: number, locale: Locale): string {
  return isSingular(count, locale)
    ? m.swarm_team_most_at_once_one({ count }, { locale })
    : m.swarm_team_most_at_once_other({ count }, { locale });
}

/** The line under the number of members at work. `most` is the highest number at one time. */
export function teamSentence(run: TeamRun, most: number, now: number, locale: Locale): string {
  const together = most > 0 ? mostAtOnce(most, locale) : "";
  if (run.state === "finished") {
    const length = runLength(run, now);
    const worked =
      length === undefined
        ? ""
        : m.swarm_team_worked_for({ time: formatTeamDuration(length, locale) }, { locale });
    return [worked, together].filter(Boolean).join(" ");
  }
  const told = countTexts(run.members, TOLD_STATES, locale);
  if (told.length > 0) return [`${told.join(", ")}.`, together].filter(Boolean).join(" ");
  if (run.attention.length > 0) return together;
  return [overview.swarm_overview_sentence_calm({}, { locale }), together]
    .filter(Boolean)
    .join(" ");
}

/** `Waiting for s1-stream`, with every member that the wait names. */
export function waitText(
  member: { name: string; waitingFor?: string },
  waits: readonly TeamWait[],
  locale: Locale
): string | undefined {
  const names = waits.flatMap(wait => (wait.from === member.name ? [wait.to] : []));
  if (names.length === 0 && member.waitingFor) names.push(member.waitingFor);
  if (names.length === 0) return undefined;
  return m.swarm_team_waiting_for(
    { member: formatTeamList([...new Set(names)], locale) },
    { locale }
  );
}

/** What a member does now, in one line. A stop gives its cause, never the text of the provider. */
export function doingText(member: TeamMember, locale: Locale): string {
  if (member.state === "failed" && member.cause) return teamCauseText(member.cause, locale);
  return member.headline || member.task;
}

/** `8 finished, 1 closed without a report`. */
export function stateCounts(members: readonly TeamMember[], locale: Locale): string {
  return countTexts(members, WORK_STATE_ORDER, locale).join(", ");
}
