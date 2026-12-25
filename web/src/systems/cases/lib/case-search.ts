/** What the address of a case screen carries: the query of the list and the selection of a case. */
import { EVENT_KINDS } from "../types";

export type CasePeriod = "day" | "week" | "month";
export type CaseStage = "worked" | "no_work" | "all";

export interface CaseListSearch {
  q?: string;
  state?: string[];
  source?: string[];
  agent?: string[];
  project?: string[];
  period?: CasePeriod;
  stage?: CaseStage;
  /** Cases that one session worked on, from the session inspector. */
  session?: string;
  /** One profile of the All profiles view. A window that shows one profile ignores it. */
  profile?: string;
}

/** The views of one case, in the order of the switch. */
export const CASE_VIEWS = ["path", "lanes", "graph", "events"] as const;
export type CaseViewId = (typeof CASE_VIEWS)[number];

export interface CaseDetailSearch {
  /** The selected attempt. */
  attempt?: string;
  /** Select the attempt of this session once the case loads. */
  session?: string;
  /** Absent: the view that the window remembers. */
  view?: CaseViewId;
  /** The event kinds that All events shows. Absent: every kind. */
  kind?: string[];
}

const PERIODS: readonly CasePeriod[] = ["day", "week", "month"];
const STAGES: readonly CaseStage[] = ["worked", "no_work", "all"];

const text = (value: unknown) => (typeof value === "string" ? value.trim() : "");

function values(value: unknown): string[] | undefined {
  const raw = Array.isArray(value) ? value : typeof value === "string" ? [value] : [];
  const kept = [...new Set(raw.flatMap(item => text(item) || []))];
  return kept.length > 0 ? kept : undefined;
}

const oneOf = <T extends string>(options: readonly T[], value: unknown): T | undefined =>
  (options as readonly unknown[]).includes(value) ? (value as T) : undefined;

/** Unknown keys and empty values drop, so a shared link never carries a broken query. */
export function validateCaseListSearch(search: Record<string, unknown>): CaseListSearch {
  const result: CaseListSearch = {};
  const q = text(search.q);
  if (q) result.q = q;
  for (const key of ["state", "source", "agent", "project"] as const) {
    const kept = values(search[key]);
    if (kept) result[key] = kept;
  }
  const period = oneOf(PERIODS, search.period);
  if (period) result.period = period;
  const stage = oneOf(STAGES, search.stage);
  const session = text(search.session);
  // "worked" is the default, so it only says something next to a search or a session, which cover
  // every signal.
  if (stage && (stage !== "worked" || q || session)) result.stage = stage;
  if (session) result.session = session;
  const profile = text(search.profile);
  if (profile) result.profile = profile;
  return result;
}

export function validateCaseDetailSearch(search: Record<string, unknown>): CaseDetailSearch {
  const result: CaseDetailSearch = {};
  const attempt = text(search.attempt);
  if (attempt) result.attempt = attempt;
  const session = text(search.session);
  if (session) result.session = session;
  const view = oneOf(CASE_VIEWS, search.view);
  if (view) result.view = view;
  const kind = values(search.kind)?.filter(item => oneOf(EVENT_KINDS, item));
  if (kind && kind.length > 0) result.kind = kind;
  return result;
}

const DAY_MS = 86_400_000;
const PERIOD_DAYS: Record<CasePeriod, number> = { day: 1, week: 7, month: 30 };

/** The start of a period, to the minute, so one minute of reads share one query. */
export function periodStart(period: CasePeriod, now: number): string {
  const start = now - PERIOD_DAYS[period] * DAY_MS;
  return new Date(Math.floor(start / 60_000) * 60_000).toISOString();
}

/** Any search or filter. The default list shows only cases that had work. */
export const hasQuery = (search: CaseListSearch) =>
  Boolean(
    search.q ||
    search.state ||
    search.source ||
    search.agent ||
    search.project ||
    search.period ||
    search.session ||
    search.profile
  );

/** A search or a session also covers signals with no work started (US-001). */
export function stageOf(search: CaseListSearch): CaseStage {
  if (search.stage) return search.stage;
  return search.q || search.session ? "all" : "worked";
}
