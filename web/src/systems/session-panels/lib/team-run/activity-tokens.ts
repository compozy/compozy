/** Token reports of the run at the shown moment, one row for each member and model. */
import { stateAt, type ActivityMoment } from "./activity-moment";
import type { ActivityPerson } from "./activity-people";
import type { TeamActivity, TeamSpan, TeamTokenRow } from "./types";

/**
 * The newest moment has the totals of the program. A held moment has the reports of the turns that
 * ended until then. `all` holds each turn of the tab, also the ones after the moment.
 */
export function tokenRowsAt(
  activity: TeamActivity,
  people: readonly ActivityPerson[],
  moment: ActivityMoment,
  all: readonly TeamSpan[]
): readonly TeamTokenRow[] {
  if (moment.live) return activity.tokens;
  const known = new Map(activity.tokens.map(row => [row.member, row]));
  const personOf = new Map(people.map(person => [person.id, person]));
  const rows = new Map<string, TeamTokenRow>();
  for (const { member, model, tokens, kind, to } of moment.spans) {
    // Only a turn uses tokens. A wait has none, so its missing report says nothing.
    if (to === null || (kind !== "work" && tokens === undefined)) continue;
    const key = JSON.stringify([
      member,
      tokens === undefined ? undefined : model,
      tokens === undefined,
    ]);
    const row = rows.get(key);
    if (row) {
      if (tokens !== undefined) rows.set(key, { ...row, tokens: (row.tokens ?? 0) + tokens });
      continue;
    }
    const person = personOf.get(member);
    rows.set(key, {
      member,
      groupId: person?.groupId ?? known.get(member)?.groupId,
      model: tokens === undefined ? undefined : model,
      state: (person && stateAt(person, moment, all)) ?? "closed",
      tokens,
    });
  }
  return withoutRepeatedGaps([...rows.values()]);
}

/** The total of the program names only the members without any report, and this one does the same. */
function withoutRepeatedGaps(rows: readonly TeamTokenRow[]): readonly TeamTokenRow[] {
  const reported = new Set(rows.flatMap(row => (row.tokens === undefined ? [] : [row.member])));
  return rows.filter(row => row.tokens !== undefined || !reported.has(row.member));
}

export interface RankedMember {
  member: string;
  tokens: number;
}

/** The member with the most tokens first. A member with two models has one place. */
export function rankTokens(rows: readonly TeamTokenRow[]): readonly RankedMember[] {
  const totals = new Map<string, number>();
  for (const { member, tokens } of rows) {
    if (tokens) totals.set(member, (totals.get(member) ?? 0) + tokens);
  }
  return [...totals]
    .map(([member, tokens]) => ({ member, tokens }))
    .sort((a, b) => b.tokens - a.tokens || (a.member < b.member ? -1 : 1));
}
