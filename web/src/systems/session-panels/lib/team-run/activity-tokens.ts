/** Tokens of the run by member and by model, at the shown moment. */
import type { ActivityMoment } from "./activity-moment";
import type { ActivityPerson } from "./activity-people";
import type { TeamActivity, TeamSpan, TeamTokenRow, WorkState } from "./types";

export type TokenOutcome = "finished" | "open" | "closed";

export interface TokenUse {
  /** `null` when the provider did not report a model. */
  model: string | null;
  tokens: number;
}

export interface MemberTokens {
  person: ActivityPerson;
  outcome: TokenOutcome;
  /** `null` when the member worked and its provider sent no report. */
  uses: readonly TokenUse[] | null;
  total: number;
}

function outcomeOf(state: WorkState | undefined): TokenOutcome {
  if (state === "finished" || state === "closed") return state;
  return "open";
}

function groupBy<T>(items: readonly T[], keyOf: (item: T) => string): ReadonlyMap<string, T[]> {
  const groups = new Map<string, T[]>();
  for (const item of items) {
    const key = keyOf(item);
    const group = groups.get(key);
    if (group) group.push(item);
    else groups.set(key, [item]);
  }
  return groups;
}

interface Report {
  model?: string;
  tokens?: number;
}

/** One entry for each model. Zero is a report, and an absent count is none. */
function usesOf(reports: readonly Report[]): readonly TokenUse[] | null {
  const totals = new Map<string | null, number>();
  for (const { model, tokens } of reports) {
    if (tokens !== undefined) totals.set(model ?? null, (totals.get(model ?? null) ?? 0) + tokens);
  }
  if (totals.size === 0) return null;
  return [...totals].map(([model, tokens]) => ({ model, tokens }));
}

function memberTokens(
  person: ActivityPerson,
  outcome: TokenOutcome,
  reports: readonly Report[]
): MemberTokens {
  const uses = usesOf(reports);
  return {
    person,
    outcome,
    uses,
    total: uses?.reduce((sum, use) => sum + use.tokens, 0) ?? 0,
  };
}

/** The end of a member is true only when none of its turns comes after the moment. */
function endedBy(at: number, spans: readonly TeamSpan[]): boolean {
  return spans.every(span => span.to !== null && span.to <= at);
}

/**
 * The newest moment has the totals of the program. A held moment has the reports of the turns that
 * ended until then. `all` holds each turn of the tab, also after the moment.
 */
export function tokensAt(
  activity: TeamActivity,
  people: readonly ActivityPerson[],
  moment: ActivityMoment,
  all: readonly TeamSpan[]
): readonly MemberTokens[] {
  const rows = groupBy<TeamTokenRow>(activity.tokens, row => row.member);
  if (moment.live) {
    return people.flatMap(person => {
      const own = rows.get(person.id);
      return own ? [memberTokens(person, outcomeOf(own[0]?.state ?? person.state), own)] : [];
    });
  }
  const turns = groupBy(
    moment.spans.filter(span => span.kind === "work" && span.to !== null),
    span => span.member
  );
  const later = groupBy(all, span => span.member);
  return people.flatMap(person => {
    const own = turns.get(person.id);
    if (!own) return [];
    const ended = endedBy(moment.at, later.get(person.id) ?? []);
    const state = rows.get(person.id)?.[0]?.state ?? person.state;
    return [memberTokens(person, ended ? outcomeOf(state) : "open", own)];
  });
}

/** The members with the most tokens first. */
export function rankTokens(tokens: readonly MemberTokens[]): readonly MemberTokens[] {
  return tokens.filter(item => item.total > 0).sort((a, b) => b.total - a.total);
}
