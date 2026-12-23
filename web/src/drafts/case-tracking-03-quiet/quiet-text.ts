/** Words of the quiet heartbeats. The reason sentences are the ones of the Heartbeat page. */
import type { Locale } from "@compozy/i18n";
import * as editors from "@compozy/i18n/messages/agent_editors";
import * as m from "@compozy/i18n/messages/cases";

import { agentName } from "../case-tracking-shared/fixtures/agents";
import { QUIET_NOW } from "../case-tracking-shared/fixtures/quiet";
import { clock, day } from "../case-tracking-shared/format";
import type { QuietAgentState, QuietCheckGroup } from "../case-tracking-shared/model";

/** The record of each source is missing, so "Nothing found" would claim too much. */
export const isUnproven = (group: QuietCheckGroup) => group.evidence === "unknown";

export function reasonLabel(group: QuietCheckGroup, locale: Locale): string {
  if (isUnproven(group)) return m.cases_quiet_not_recorded({}, { locale });
  return storedLabel(group.reason, locale);
}

function storedLabel(reason: QuietCheckGroup["reason"], locale: Locale): string {
  switch (reason) {
    case "source_failed":
      return m.cases_quiet_source_failed({}, { locale });
    case "outside_active_window":
      return m.cases_quiet_outside({}, { locale });
    case "not_run":
      return m.cases_quiet_not_run({}, { locale });
    case "nothing_changed":
      return m.cases_quiet_unchanged({}, { locale });
    case "nothing_found":
      return m.cases_quiet_nothing({}, { locale });
  }
}

function notRunText(raw: string | undefined, locale: Locale): string {
  switch (raw) {
    case "session_prompt_active":
      return editors.agent_editors_it_was_busy_in_its_main_chat_so({}, { locale });
    case "heartbeat_rate_limited":
      return editors.agent_editors_it_checked_in_very_recently_so_it_waited({}, { locale });
    default:
      return editors.agent_editors_it_skipped_this_one({}, { locale });
  }
}

export const failedSources = (group: QuietCheckGroup) =>
  (group.sources ?? []).filter(source => source.error);

/** Only the present is stored, so nothing here says when a pause began. */
export function standingText(agent: QuietAgentState, locale: Locale): string | null {
  const name = agentName(agent.agent_name);
  if (agent.state === "paused") return m.cases_quiet_paused({ agent: name }, { locale });
  if (!agent.checks_enabled) return m.cases_quiet_off({ agent: name }, { locale });
  return null;
}

function hoursText(agent: QuietAgentState, locale: Locale): string | null {
  const [hours, ...others] = agent.active_hours ?? [];
  if (!hours || others.length > 0) return null;
  return m.cases_quiet_outside_help({ from: hours.start, to: hours.end }, { locale });
}

export function reasonHelp(
  agent: QuietAgentState,
  group: QuietCheckGroup,
  locale: Locale
): string | null {
  if (isUnproven(group)) {
    const reason = storedLabel(group.reason, locale);
    return m.cases_quiet_not_recorded_help({ reason }, { locale });
  }
  switch (group.reason) {
    case "source_failed": {
      const names = failedSources(group).map(source => source.source_id);
      const source = new Intl.ListFormat(locale, { type: "conjunction" }).format(names);
      return m.cases_quiet_source_failed_help({ source }, { locale });
    }
    case "outside_active_window":
      return hoursText(agent, locale);
    case "not_run":
      return notRunText(group.raw_reason, locale);
    case "nothing_changed":
      return m.cases_quiet_unchanged_help({}, { locale });
    case "nothing_found":
      return m.cases_quiet_nothing_help({}, { locale });
  }
}

/** A time of today, or the day and the time. */
export function stamp(iso: string, locale: Locale): string {
  const time = clock(iso, locale);
  return iso.slice(0, 10) === QUIET_NOW.slice(0, 10) ? time : `${day(iso, locale)}, ${time}`;
}

/** Days when the group spans more than one, so a range never mixes a day with a time of another. */
export function rangeText(group: QuietCheckGroup, locale: Locale): string {
  const { first_at: first, last_at: last } = group;
  if (group.count === 1) return stamp(last, locale);
  const oneDay = first.slice(0, 10) === last.slice(0, 10);
  return m.cases_quiet_range(
    {
      from: oneDay ? stamp(first, locale) : day(first, locale),
      to: oneDay ? clock(last, locale) : day(last, locale),
    },
    { locale }
  );
}
