/** Names and counts in the Activity views. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/swarm_activity";

import { OPERATOR_NAMES, personById, type ActivityPerson } from "./activity-people";
import type { TurnTexts } from "./activity-trace";
import { formatTeamClock } from "./format";
import type { TeamSpan, WorkState } from "./types";
import { workStateWord } from "./work-state";

/** `You` for the operator, and the member name for a member. */
export function authorName(id: string, people: readonly ActivityPerson[], locale: Locale): string {
  if (OPERATOR_NAMES.includes(id)) return m.swarm_activity_you_name({}, { locale });
  return personById(people, id)?.name ?? id;
}

const lists = new Map<Locale, Intl.ListFormat>();

/** The readers inside a sentence, such as "s1 and you". */
export function readerNames(
  ids: readonly string[],
  people: readonly ActivityPerson[],
  locale: Locale
): string {
  let format = lists.get(locale);
  if (!format) {
    format = new Intl.ListFormat(locale, { style: "long", type: "conjunction" });
    lists.set(locale, format);
  }
  return format.format(
    ids.map(id =>
      OPERATOR_NAMES.includes(id)
        ? m.swarm_activity_you({}, { locale })
        : (personById(people, id)?.name ?? id)
    )
  );
}

export function messageCount(count: number, locale: Locale): string {
  return count === 1
    ? m.swarm_activity_messages_one({}, { locale })
    : m.swarm_activity_messages_other({ count: count.toLocaleString(locale) }, { locale });
}

export function callCountText(count: number, locale: Locale): string {
  return count === 1
    ? m.swarm_activity_turn_calls_one({}, { locale })
    : m.swarm_activity_turn_calls_other({ count: count.toLocaleString(locale) }, { locale });
}

export function failedCountText(count: number, locale: Locale): string {
  return count === 1
    ? m.swarm_activity_turn_failed_one({}, { locale })
    : m.swarm_activity_turn_failed_other({ count: count.toLocaleString(locale) }, { locale });
}

/** The words of an interval without a label. */
function intervalName({ kind, from }: TeamSpan, locale: Locale): string {
  if (kind === "wait") return m.swarm_activity_turn_waited({}, { locale });
  if (kind === "needs_you") return m.swarm_activity_turn_needs_you({}, { locale });
  if (kind === "failed") return m.swarm_activity_turn_stopped({}, { locale });
  return m.swarm_activity_turn({ time: formatTeamClock(from, locale) }, { locale });
}

export function turnTexts(locale: Locale): TurnTexts {
  return {
    unavailable: m.swarm_activity_details_unavailable({}, { locale }),
    notLoaded: m.swarm_activity_details_not_loaded({}, { locale }),
    failed: m.swarm_activity_details_failed({}, { locale }),
    lead: m.swarm_activity_leads({}, { locale }),
    name: span => intervalName(span, locale),
  };
}

/** What a participant does, for its place on the map. */
export function personStateText(
  person: ActivityPerson,
  state: WorkState | undefined,
  live: boolean,
  locale: Locale
): string {
  if (person.lead) return m.swarm_activity_leads({}, { locale });
  if (state === undefined) return m.swarm_activity_left_swarm({}, { locale });
  if (live && state === "waiting" && person.waitingFor) {
    return m.swarm_activity_waits_for({ member: person.waitingFor }, { locale });
  }
  return workStateWord(state, locale);
}
