import { panelCiteNumber, feedItemNumber } from "./panel-feed";
import type { PanelItem } from "../types";

export interface CitationEntry {
  item: PanelItem;
  number: number;
  cites: number[];
  citedBy: number[];
}

function references(item: PanelItem, self: number) {
  const found = new Set<number>();
  for (const span of item.spans ?? []) {
    if (span.type !== "cite" || !span.ref) continue;
    const number = panelCiteNumber(span);
    if (number !== null && Number.isSafeInteger(number) && number > 0 && number !== self)
      found.add(number);
  }
  return [...found];
}

/** One pass over delivered references, independent of the virtualized rows on screen. */
export function citationIndex(items: readonly PanelItem[]) {
  const entries = new Map<number, CitationEntry>();
  for (const item of items) {
    const number = feedItemNumber(item);
    if (number === null || number <= 0 || !Number.isSafeInteger(number)) continue;
    entries.set(number, { item, number, cites: references(item, number), citedBy: [] });
  }
  for (const entry of entries.values()) {
    for (const ref of entry.cites) entries.get(ref)?.citedBy.push(entry.number);
  }
  return entries;
}

export function citationText(item: PanelItem) {
  return (
    item.text ??
    item.spans
      ?.map(span => {
        if (span.type === "mention" && span.name) return "@" + span.name;
        if (span.type === "cite" && span.ref) return "#" + span.ref;
        return span.text ?? "";
      })
      .join("")
  );
}
