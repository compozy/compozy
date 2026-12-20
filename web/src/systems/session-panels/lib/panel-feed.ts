import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/panels";
// Pure view model of the `feed` block (`_dx.md` "Block catalog (v1)", US-021, UT-046). The
// program owns the data: it serves a window of items, ranges on demand, and filtered or searched
// results. The host owns only view state: scroll, the marked item and the dismissed divider.

import { panelSignalTone } from "./panel-format";
import type { PanelBlock, PanelItem, PanelSpan } from "../types";

export type PanelWindow = NonNullable<PanelBlock["window"]>;

/** Program events that the feed sends (ADR-007: UI conveniences are events, not actions). */
export const FEED_EVENT = {
  range: "range",
  filter: "filter",
  search: "search",
  focus: "focus",
} as const;

/** Items asked for by one "Load earlier" request. */
export const FEED_RANGE_PAGE = 50;
/** The wait after the last keystroke before the search event goes to the program. */
export const FEED_SEARCH_DEBOUNCE_MS = 250;
/** The wait for a range answer before the feed offers Retry. */
export const FEED_RANGE_TIMEOUT_MS = 10_000;

/** Kinds that read as a plain message and carry no kind tag. */
const PLAIN_KINDS = new Set(["", "message", "note"]);

export interface FeedRow {
  item: PanelItem;
  key: string;
  number: number | null;
  /** The day label above this row, when the day changes here. */
  day: string | null;
  /** The unread divider sits above this row. */
  unread: boolean;
}

export interface FeedRange {
  first: number;
  last: number;
}

/** A stable key: the program's `key`, else its `id`, else the item number, else the position. */
export function feedItemKey(item: PanelItem, index: number): string {
  if (item.key) return `k:${item.key}`;
  if (item.id) return `i:${item.id}`;
  if (typeof item.number === "number") return `n:${item.number}`;
  return `at:${index}`;
}

export function feedItemNumber(item: PanelItem): number | null {
  return typeof item.number === "number" && Number.isFinite(item.number) ? item.number : null;
}

function localDayKey(ms: number): string {
  const date = new Date(ms);
  return `${date.getFullYear()}-${date.getMonth() + 1}-${date.getDate()}`;
}

function timeMs(iso: string | undefined): number | null {
  if (!iso) return null;
  const ms = Date.parse(iso);
  return Number.isFinite(ms) ? ms : null;
}

/** "Today", "Yesterday", or a short month and day, in the operator's time zone. */
export function feedDayLabel(ms: number, nowMs: number, locale: Locale = getLocale()): string {
  if (localDayKey(ms) === localDayKey(nowMs)) return m.panels_today({}, { locale });
  const yesterday = new Date(nowMs);
  yesterday.setDate(yesterday.getDate() - 1);
  if (localDayKey(ms) === localDayKey(yesterday.getTime()))
    return m.panels_yesterday({}, { locale });
  return new Date(ms).toLocaleDateString(getLocale(), { month: "short", day: "numeric" });
}

/** The index of the first item at or after `unreadFrom`, or -1. */
export function feedUnreadIndex(
  items: readonly PanelItem[],
  unreadFrom: number | null | undefined
): number {
  if (typeof unreadFrom !== "number") return -1;
  return items.findIndex(item => {
    const number = feedItemNumber(item);
    return number !== null && number >= unreadFrom;
  });
}

/** Loaded items from the unread divider to the newest item. */
export function feedUnreadCount(
  items: readonly PanelItem[],
  unreadFrom: number | null | undefined
): number {
  const index = feedUnreadIndex(items, unreadFrom);
  return index < 0 ? 0 : items.length - index;
}

/** Rows in program order with the day divider and the unread divider placed. */
export function feedRows(
  items: readonly PanelItem[],
  unreadFrom: number | null | undefined,
  nowMs: number,
  locale: Locale = getLocale()
): FeedRow[] {
  const unreadIndex = feedUnreadIndex(items, unreadFrom);
  let previousDay = "";
  return items.map((item, index) => {
    const ms = timeMs(item.time);
    const dayKey = ms === null ? previousDay : localDayKey(ms);
    const day = ms !== null && dayKey !== previousDay ? feedDayLabel(ms, nowMs, locale) : null;
    previousDay = dayKey;
    return {
      item,
      key: feedItemKey(item, index),
      number: feedItemNumber(item),
      day,
      unread: index === unreadIndex,
    };
  });
}

/** The program has items before the loaded window. */
export function feedHasEarlier(window: PanelWindow | null | undefined, loaded: number): boolean {
  if (!window?.has_earlier) return false;
  return window.total <= 0 || loaded < window.total;
}

/** How many items wait before the window, when the program says. */
export function feedEarlierCount(window: PanelWindow | null | undefined, loaded: number): number {
  if (!feedHasEarlier(window, loaded) || !window) return 0;
  return Math.max(0, window.total - loaded);
}

/**
 * The range before the window: one page, or down to `through` so a cited item arrives with every
 * item between it and the window. The program may clamp it to its own page size.
 */
export function feedEarlierRange(
  window: PanelWindow | null | undefined,
  through?: number
): FeedRange | null {
  if (!window || window.first <= 1) return null;
  const last = window.first - 1;
  const page = Math.max(1, window.first - FEED_RANGE_PAGE);
  const first = through === undefined ? page : Math.max(1, Math.min(through, page));
  return { first, last };
}

/** The `unread_from` the divider uses: none once the reader marked it read. */
export function feedUnreadFrom(
  unreadFrom: PanelBlock["unread_from"],
  readThrough: number | null
): number | null {
  return typeof unreadFrom === "number" && unreadFrom !== readThrough ? unreadFrom : null;
}

/** A cited item in the page just before the window loads as an earlier range. */
export function feedCitesEarlierPage(window: PanelWindow | null, number: number): boolean {
  return window !== null && number < window.first && window.first - number < FEED_RANGE_PAGE;
}

/** The kind tag of an item, or null for a plain message. */
export function feedKindLabel(kind: string | undefined): string | null {
  const value = (kind ?? "").trim().toLowerCase();
  if (PLAIN_KINDS.has(value) || value === "system") return null;
  return value.charAt(0).toUpperCase() + value.slice(1).replaceAll("_", " ");
}

export interface FeedFilterOption {
  id: string;
  label: string;
}

/** The lowercase author names of `items`, each once. */
export function feedAuthors(items: readonly PanelItem[]): string[] {
  const authors = new Set<string>();
  for (const item of items) {
    const author = (item.author ?? "").toLowerCase();
    if (author !== "") authors.add(author);
  }
  return [...authors];
}

/** Explicit filter IDs take precedence over the author heuristic for untyped filters. */
export function feedFilterGroups(
  filters: readonly FeedFilterOption[],
  authors: readonly string[]
): { members: FeedFilterOption[]; kinds: FeedFilterOption[] } {
  const known = new Set(authors);
  const isMember = (filter: FeedFilterOption) => {
    if (filter.id.startsWith("member:")) return true;
    if (filter.id.startsWith("kind:") || filter.id === "mentions_me") return false;
    return (
      known.has(filter.id.toLowerCase()) || known.has(filter.label.replace(/^@/, "").toLowerCase())
    );
  };
  return {
    members: filters.filter(isMember),
    kinds: filters.filter(filter => !isMember(filter)),
  };
}

/** The filter that names `name` (a member or a kind), so an author or a mention can select it. */
export function feedFilterFor(
  filters: readonly { id: string; label: string }[],
  name: string
): string | null {
  const wanted = name.replace(/^@/, "").toLowerCase();
  const member = filters.find(filter => filter.id.toLowerCase() === `member:${wanted}`);
  if (member) return member.id;
  const match = filters.find(
    filter =>
      filter.id.toLowerCase() === wanted || filter.label.replace(/^@/, "").toLowerCase() === wanted
  );
  return match?.id ?? null;
}

/** Shared by the message label and navigation rail. */
export function feedKindTone(kind?: string): "attn" | "success" | "destructive" | "neutral" {
  if (kind === "blocked") return "attn";
  if (kind === "done") return "success";
  const signal = panelSignalTone(kind);
  if (signal === "danger") return "destructive";
  if (signal === "attention") return "attn";
  return "neutral";
}

/** Height guess for a row before it is measured. */
export function feedEstimateSize(row: FeedRow): number {
  let size = row.item.kind === "system" ? 32 : 72;
  const length = (row.item.spans ?? []).reduce(
    (total, span) => total + (span.text?.length ?? 0),
    row.item.text?.length ?? 0
  );
  // A long body clamps (US-021 AC-6), so its guess stops at the clamp height.
  if (length > 320) size += 120;
  if ((row.item.media?.length ?? 0) > 0) size += 52;
  if (row.day) size += 28;
  if (row.unread) size += 28;
  return size;
}

/** The item number a `cite` span points at (`ref` "12" or "#12"), or null. */
export function panelCiteNumber(span: PanelSpan): number | null {
  const raw = (span.ref ?? span.text ?? "").trim().replace(/^#/, "");
  if (!/^\d+$/.test(raw)) return null;
  return Number(raw);
}
