/** What the server does before it cuts a page: search, filter, count, order and group. */
import type { Filter } from "@compozy/ui";

import { LIST_NOW, OTHER_SIGNALS } from "../case-tracking-shared/fixtures/cases";
import type { CaseState, CaseSummary } from "../case-tracking-shared/model";

export type SortBy = "attention" | "updated" | "opened";
export type GroupBy = "none" | "project" | "agent" | "source";

export interface ListQuery {
  text: string;
  filters: readonly Filter<string>[];
  /** Signals that no agent worked on. A search always covers them. */
  noWork: boolean;
  sortBy: SortBy;
  groupBy: GroupBy;
}

export interface ListGroup {
  key: string;
  count: number;
}

export type ListItem =
  | { kind: "group"; id: string; group: ListGroup }
  | { kind: "case"; id: string; data: CaseSummary; position: number };

export interface ListResult {
  items: ListItem[];
  /** Cases, without the group headings. */
  total: number;
  noWorkTotal: number;
}

const DAY_MS = 86_400_000;
export const PERIOD_DAYS: Readonly<Record<string, number>> = { day: 1, week: 7, month: 30 };

export const hasWork = (data: CaseSummary) => data.worked;
export const NO_WORK = "no_work";

/** A result that someone stated still shows on a signal without work. */
export const isUntouched = (data: CaseSummary) => !data.worked && data.state === "settled";

const stateKey = (data: CaseSummary): CaseState | typeof NO_WORK =>
  isUntouched(data) ? NO_WORK : data.state;

function fieldOf(data: CaseSummary, field: string): string | undefined {
  switch (field) {
    case "state":
      return stateKey(data);
    case "source":
      return data.origin.label || undefined;
    case "agent":
      return data.last_agent?.agent_name;
    default:
      return data.workspace_ids[0];
  }
}

function passes(data: CaseSummary, { field, operator, values }: Filter<string>): boolean {
  if (values.length === 0) return true;
  if (field === "time") {
    const days = PERIOD_DAYS[values[0] ?? ""] ?? 0;
    return Date.parse(LIST_NOW) - Date.parse(data.updated_at) <= days * DAY_MS;
  }
  const inside = values.includes(fieldOf(data, field) ?? "");
  return operator === "is_not" || operator === "is_not_any_of" ? !inside : inside;
}

/** `null`: no match. A match on another signal comes back with that signal (US-001.AC-5). */
function search(data: CaseSummary, text: string): CaseSummary | null {
  const wanted = text.trim().toLowerCase();
  if (!wanted) return data;
  const [first] = data.origin.signals;
  const own = [data.title, data.case_key, first?.key, first?.title, first?.url];
  if (own.some(value => value?.toLowerCase().includes(wanted))) return data;
  const other = OTHER_SIGNALS[data.id]?.find(
    item => item.key.toLowerCase().includes(wanted) || item.title.toLowerCase().includes(wanted)
  );
  return other ? { ...data, matched_signal: { key: other.key, title: other.title } } : null;
}

function order(sortBy: SortBy) {
  const latest = (a: CaseSummary, b: CaseSummary) => b.updated_at.localeCompare(a.updated_at);
  if (sortBy === "opened") {
    return (a: CaseSummary, b: CaseSummary) => b.opened_at.localeCompare(a.opened_at);
  }
  if (sortBy === "updated") return latest;
  return (a: CaseSummary, b: CaseSummary) =>
    Number(b.needs_operator) - Number(a.needs_operator) || latest(a, b);
}

function toItems(rows: readonly CaseSummary[], groupBy: GroupBy): ListItem[] {
  const item = (data: CaseSummary, position: number): ListItem => ({
    kind: "case",
    id: data.id,
    data,
    position,
  });
  if (groupBy === "none") return rows.map(item);
  const groups = new Map<string, CaseSummary[]>();
  for (const row of rows) {
    const key = fieldOf(row, groupBy) ?? "";
    const members = groups.get(key);
    if (members) members.push(row);
    else groups.set(key, [row]);
  }
  let position = 0;
  return [...groups].flatMap(([key, members]): ListItem[] => [
    { kind: "group", id: `group-${key}`, group: { key, count: members.length } },
    ...members.map(row => item(row, position++)),
  ]);
}

export function runQuery(cases: readonly CaseSummary[], query: ListQuery): ListResult {
  const searching = query.text.trim() !== "";
  const matched = cases.flatMap(data => {
    if (!query.filters.every(filter => passes(data, filter))) return [];
    const found = search(data, query.text);
    return found ? [found] : [];
  });
  const noWorkTotal = matched.reduce((sum, data) => sum + (hasWork(data) ? 0 : 1), 0);
  // A filter by "No work started" asks for them too.
  const asked = query.filters.some(
    filter => filter.field === "state" && filter.values.includes(NO_WORK)
  );
  const all = searching || query.noWork || asked;
  const rows = matched.filter(data => all || hasWork(data)).toSorted(order(query.sortBy));
  return {
    items: toItems(rows, query.groupBy),
    total: rows.length,
    noWorkTotal: searching || asked ? 0 : noWorkTotal,
  };
}
