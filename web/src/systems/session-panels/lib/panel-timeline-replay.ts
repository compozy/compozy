import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/panels";
import type { LaneChartMark, LaneChartSpan } from "@compozy/ui";

const clock = (locale: string) =>
  new Intl.DateTimeFormat(locale, {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hourCycle: "h23",
  });

const clocks = { en: clock("en"), "pt-BR": clock("pt-BR") };
export function replayClock(at: number): string {
  return clocks[getLocale()].format(at);
}

/** Preserve the first wire ID. Generated IDs cannot shadow any wire ID, even one later in the frame. */
export function timelineEntriesWithIds<T extends { id?: string }>(
  entries: readonly T[],
  legacyIdentity: (entry: T) => readonly unknown[]
) {
  const reserved = new Set(entries.map(entry => entry.id));
  const counts = new Map<string, number>();
  return entries.map(entry => {
    const base = entry.id == null ? legacyIdentity(entry) : ["id", entry.id];
    const key = JSON.stringify(base);
    let occurrence = counts.get(key) ?? 0;
    let id = entry.id;
    if (id == null || occurrence > 0) {
      do {
        id = JSON.stringify([base, occurrence++]);
      } while (reserved.has(id));
    }
    counts.set(key, Math.max(1, occurrence));
    return { entry, id };
  });
}

/** Count concurrent spans, treating adjacent intervals as a handoff, never an overlap. */
export function replayConcurrency(spans: readonly LaneChartSpan[], from: number, cursor: number) {
  const changes = new Map<number, number>();
  for (const span of spans) {
    const start = Math.max(from, Date.parse(span.from));
    const end = Date.parse(span.to);
    if (start > cursor || (!span.open && end <= start)) continue;
    changes.set(start, (changes.get(start) ?? 0) + 1);
    if (!span.open && end <= cursor) changes.set(end, (changes.get(end) ?? 0) - 1);
  }
  let active = 0;
  let peak = 0;
  const points = [...changes]
    .sort(([a], [b]) => a - b)
    .map(([at, delta]) => {
      active += delta;
      peak = Math.max(peak, active);
      return { at, active };
    });
  return { points, active, peak };
}

export interface ReplayEntry {
  key: string;
  lane: string;
  at: number;
  end?: number;
  tone: LaneChartSpan["tone"] | "neutral";
  label: string;
  detail?: string;
}

/** Rebuild the inspector from this frame. A pin retains identity, never a stale duration or outcome. */
export function replayEntries(
  spans: readonly LaneChartSpan[],
  marks: readonly LaneChartMark[],
  from: number,
  cursor: number,
  locale: Locale = getLocale()
) {
  const entries: ReplayEntry[] = [];
  for (const span of spans) {
    const at = Date.parse(span.from);
    const end = Date.parse(span.to);
    const open = span.open || end > cursor;
    if (at > cursor || (!open && end < from)) continue;
    entries.push({
      key: JSON.stringify([span.lane, span.id, at]),
      lane: span.lane,
      at,
      end: open ? cursor : Math.max(at, end),
      tone: open && (span.tone === "done" || span.tone === "failed") ? "running" : span.tone,
      label: span.label || m.panels_turn({}, { locale }),
      detail: !span.open && end > cursor ? undefined : span.note,
    });
  }
  for (const mark of marks) {
    const at = Date.parse(mark.at);
    if (at < from || at > cursor) continue;
    entries.push({
      key: JSON.stringify([mark.lane, mark.id, at, "mark"]),
      lane: mark.lane,
      at,
      label: mark.label,
      tone: mark.tone ?? "neutral",
    });
  }
  return entries.sort((a, b) => a.at - b.at);
}
