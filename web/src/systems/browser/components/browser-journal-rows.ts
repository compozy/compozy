import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { browserLocation, browserPageTitle } from "../lib/browser-address";
import type { BrowserJournalEntry } from "../types";
import { browserJournalKind, journalFamily } from "./browser-journal-kind";

export interface JournalItem {
  project?: string;
  entry: BrowserJournalEntry;
  actor: string;
  session?: string;
  sessionId?: string;
  title: string;
  /** Empty if the event has no tab. */
  tab: string;
  open?: boolean;
  icon?: string;
  duration?: number;
  outcome?: string;
  errorCode?: string;
  errorMessage?: string;
  day: string;
}

export interface JournalRow {
  id: string;
  day: string;
  heading: boolean;
  item: JournalItem;
  run?: JournalItem[];
  expanded?: boolean;
}

export function journalDay(iso: string, now: Date, locale: Locale = getLocale()) {
  const date = new Date(iso);
  if (date.toDateString() === now.toDateString()) return m.browser_today({}, { locale });
  const yesterday = new Date(now);
  yesterday.setDate(now.getDate() - 1);
  if (date.toDateString() === yesterday.toDateString()) return m.browser_yesterday({}, { locale });
  return date.toLocaleDateString(locale, {
    weekday: "short",
    month: "short",
    day: "numeric",
    year: date.getFullYear() === now.getFullYear() ? undefined : "numeric",
  });
}

export function journalTitle(entry: BrowserJournalEntry, locale: Locale = getLocale()) {
  const summary = entry.summary.trim();
  return summary && summary !== entry.kind ? summary : browserJournalKind(entry.kind, locale).label;
}

export function tabLabel(url: string, title?: string, locale: Locale = getLocale()) {
  const page = browserPageTitle(title, url, locale);
  const host = browserLocation(url).host;
  return host && host !== page ? page + " · " + host : page;
}

function sameRun(first: JournalItem, next: JournalItem) {
  const a = first.entry,
    b = next.entry;
  return (
    first.day === next.day &&
    first.tab !== "" &&
    a.tab_id === b.tab_id &&
    first.actor === next.actor &&
    first.sessionId === next.sessionId &&
    first.outcome === next.outcome &&
    !a.artifact_id &&
    !b.artifact_id &&
    journalFamily(a.kind) === journalFamily(b.kind) &&
    Math.abs(Date.parse(a.created_at) - Date.parse(b.created_at)) < 60000
  );
}
export function journalRows(items: JournalItem[], expanded: ReadonlySet<string>) {
  const rows: JournalRow[] = [];
  let lastDay = "";
  for (let i = 0; i < items.length;) {
    const item = items[i]!;
    const id = item.entry.id;
    const heading = item.day !== lastDay;
    lastDay = item.day;
    const start = i++;
    while (i < items.length && sameRun(item, items[i]!)) i++;
    if (i === start + 1) {
      rows.push({ id, item, day: item.day, heading });
      continue;
    }
    const run = items.slice(start, i);
    const runId = "run:" + run.at(-1)!.entry.id;
    rows.push({ id: runId, day: item.day, item, heading, run, expanded: expanded.has(runId) });
    if (expanded.has(runId))
      for (const child of run)
        rows.push({ id: child.entry.id, item: child, day: child.day, heading: false });
  }
  return rows;
}
