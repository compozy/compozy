"use client";

import * as React from "react";

import { renderedLines } from "../code-viewer-selection";
import {
  FIND_DIRECT_PAINT_LIMIT,
  FIND_PAINT_BUDGET,
  matchesInWindow,
  visibleCharWindow,
} from "../find-highlight-window";
import { revealRange } from "../reveal-range";

/** One find match: a 1-based line and a half-open UTF-16 range within that line's text. */
export interface CodeViewerMatch {
  line: number;
  start: number;
  end: number;
}

/** Marks a viewer that paints matches; the highlight rules hold only inside it. */
const FIND_HOST_ATTRIBUTE = "data-find-highlights";

type HighlightRegistry = Map<string, unknown>;
type HighlightConstructor = new (...ranges: Range[]) => unknown;

function highlightApi(): { registry: HighlightRegistry; Highlight: HighlightConstructor } | null {
  const css = globalThis.CSS as (typeof CSS & { highlights?: HighlightRegistry }) | undefined;
  const Highlight = (globalThis as { Highlight?: HighlightConstructor }).Highlight;
  if (!css?.highlights || !Highlight) return null;
  return { registry: css.highlights, Highlight };
}

/**
 * Turns the highlight rules of the container's Pierre hosts on or off. A `::highlight` rule makes
 * the browser compute a highlight style for each element it can match, on every restyle, so a
 * viewer with no search must match none.
 */
function markHosts(container: HTMLElement, searching: boolean): void {
  for (const host of container.querySelectorAll("diffs-container")) {
    host.toggleAttribute(FIND_HOST_ATTRIBUTE, searching);
  }
}

/** A DOM range over `[start, end)` of a rendered line's text, across its token spans. */
function lineRange(line: Element, start: number, end: number): Range | null {
  const walker = line.ownerDocument.createTreeWalker(line, NodeFilter.SHOW_TEXT);
  const range = line.ownerDocument.createRange();
  let offset = 0;
  let started = false;
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    const length = node.nodeValue?.length ?? 0;
    if (!started && start < offset + length) {
      range.setStart(node, start - offset);
      started = true;
    }
    if (started && end <= offset + length) {
      range.setEnd(node, end - offset);
      return range;
    }
    offset += length;
  }
  return null;
}

/** Glyphs measured to get the monospace width; a short prefix keeps the measurement cheap. */
const CHAR_SAMPLE = 32;
/** Frames the current match may take to settle in view while its line renders and is measured. */
const REVEAL_ATTEMPTS = 8;

/**
 * The visible character span of a long rendered line, from its box, the viewport, and one glyph
 * width measured near the line's start. Never measures ranges deep inside the line.
 */
function lineCharWindow(line: Element, view: DOMRect, wrap: boolean): [number, number] | null {
  const length = line.textContent?.length ?? 0;
  const sample = Math.min(CHAR_SAMPLE, length);
  const probe = sample > 0 ? lineRange(line, 0, sample) : null;
  if (!probe) return null;
  const prefix = probe.getBoundingClientRect();
  const charWidth = prefix.width / sample;
  const box = line.getBoundingClientRect();
  const lineBox = {
    top: box.top,
    bottom: box.bottom,
    left: prefix.left,
    right: box.right,
  };
  return visibleCharWindow({ line: lineBox, view, charWidth, length, wrap });
}

/** Spans of `[start, end)` covering the matches, touching or overlapping ones joined. */
function mergedSpans(entries: readonly { match: CodeViewerMatch }[]): [number, number][] {
  const spans: [number, number][] = [];
  for (const { match } of entries) {
    const last = spans.at(-1);
    if (last && match.start <= last[1]) last[1] = Math.max(last[1], match.end);
    else spans.push([match.start, match.end]);
  }
  return spans;
}

/**
 * Paints find matches over the virtualized lines with the CSS Custom Highlight API, so
 * Pierre's DOM is never rewritten. Only rendered lines get ranges, and on a line with many
 * matches only the visible ones, within a fixed budget (`visibleMatchIndexes`); `sync` runs again
 * after every render or scroll. The full match list still drives the count and navigation.
 * A new current match (or `revealKey`) also moves its text into view inside a long line.
 * Without the API (older engines, jsdom) nothing is painted.
 */
export function useCodeViewerFind(
  matches: readonly CodeViewerMatch[],
  active: number | null,
  wrap = false,
  revealKey?: string | number
) {
  const id = React.useId().replace(/[^a-zA-Z0-9]/g, "");
  const names = React.useMemo(
    () => ({ all: `cz-find-${id}`, active: `cz-find-active-${id}` }),
    [id]
  );
  const containerRef = React.useRef<HTMLDivElement | null>(null);
  const byLine = React.useMemo(() => {
    const map = new Map<number, { match: CodeViewerMatch; index: number }[]>();
    matches.forEach((match, index) => {
      const list = map.get(match.line);
      if (list) list.push({ match, index });
      else map.set(match.line, [{ match, index }]);
    });
    return map;
  }, [matches]);

  const revealsLeftRef = React.useRef(0);

  /** Paints the rendered lines; `true` asks for another frame, to settle the current match. */
  const sync = React.useCallback((): boolean => {
    const api = highlightApi();
    const container = containerRef.current;
    if (!api) return false;
    if (container) markHosts(container, byLine.size > 0);
    if (!container || byLine.size === 0) {
      api.registry.delete(names.all);
      api.registry.delete(names.active);
      return false;
    }
    const all: Range[] = [];
    const current: Range[] = [];
    const view = container.getBoundingClientRect();
    // `null` while the current match has no rendered line: a later render or scroll syncs again.
    let shown: boolean | null = null;
    for (const line of renderedLines(container)) {
      const found = byLine.get(Number(line.getAttribute("data-line")));
      if (!found) continue;
      // The current match always paints; the rest share one bounded budget (perf audit P-4).
      const activeEntry = found.find(entry => entry.index === active);
      if (activeEntry) {
        const range = lineRange(line, activeEntry.match.start, activeEntry.match.end);
        if (range) {
          current.push(range);
          if (revealsLeftRef.current > 0) shown = revealRange(container, line, range, wrap);
        }
      }
      const window =
        found.length > FIND_DIRECT_PAINT_LIMIT ? lineCharWindow(line, view, wrap) : null;
      const visible = matchesInWindow(
        found.map(entry => entry.match.start),
        window,
        FIND_PAINT_BUDGET - all.length
      );
      // Touching matches paint as one range: each range costs paint time inside a long line.
      const others: { match: CodeViewerMatch }[] = [];
      for (const position of visible) {
        const entry = found[position]!;
        if (entry.index !== active) others.push(entry);
      }
      for (const [start, end] of mergedSpans(others)) {
        const range = lineRange(line, start, end);
        if (range) all.push(range);
      }
    }
    api.registry.set(names.all, new api.Highlight(...all));
    api.registry.set(names.active, new api.Highlight(...current));
    if (revealsLeftRef.current === 0 || shown === null) return false;
    revealsLeftRef.current = shown ? 0 : revealsLeftRef.current - 1;
    return revealsLeftRef.current > 0;
  }, [active, byLine, names, wrap]);

  // `scheduleSync` stays stable, so Pierre's options never change with the matches.
  const syncRef = React.useRef(sync);
  const frameRef = React.useRef<number | null>(null);
  const scheduleSync = React.useCallback(() => {
    if (frameRef.current !== null) return;
    function run() {
      frameRef.current = syncRef.current() ? requestAnimationFrame(run) : null;
    }
    frameRef.current = requestAnimationFrame(run);
  }, []);
  // New matches or a new current match repaint on the next frame.
  React.useLayoutEffect(() => {
    syncRef.current = sync;
    scheduleSync();
  }, [sync, scheduleSync]);

  const activeMatch = active === null ? undefined : matches[active];
  const activeLine = activeMatch?.line;
  const activeStart = activeMatch?.start;
  const activeEnd = activeMatch?.end;
  React.useEffect(() => {
    revealsLeftRef.current = activeLine === undefined ? 0 : REVEAL_ATTEMPTS;
    scheduleSync();
  }, [activeLine, activeStart, activeEnd, revealKey, wrap, scheduleSync]);

  React.useEffect(
    () => () => {
      if (frameRef.current !== null) cancelAnimationFrame(frameRef.current);
      frameRef.current = null;
      const api = highlightApi();
      api?.registry.delete(names.all);
      api?.registry.delete(names.active);
    },
    [names]
  );

  // Rules live in the shadow root; colours stay token variables inherited from the host.
  const searched = `:host([${FIND_HOST_ATTRIBUTE}])`;
  const unsafeCSS = `${searched} ::highlight(${names.all}) { background-color: var(--color-brand-tint); }
${searched} ::highlight(${names.active}) { background-color: var(--color-brand-tint-strong); text-decoration: underline 2px var(--color-brand); }`;

  return { containerRef, scheduleSync, unsafeCSS };
}
