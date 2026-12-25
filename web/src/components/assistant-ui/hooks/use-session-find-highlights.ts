import { type RefObject, useEffect, useId } from "react";

import { collectFindRanges } from "../session-find-ranges";

/*
 * In-transcript match marks (S8) through the CSS Custom Highlight API: every
 * occurrence of the searched texts inside the rendered rows is painted as
 * `::highlight(session-find-match)`, the first occurrence of each text in the
 * active match's row as `::highlight(session-find-active)` (styles in
 * `src/styles.css`).
 * Ranges are cut with the daemon's per-code-point folding, in the original
 * text, so Unicode case pairs (İ, final sigma) never shift an offset.
 *
 * `CSS.highlights` is one registry for the whole document, so the two names are
 * shared: every mounted viewport contributes its ranges and the union is what
 * gets registered. A viewport closing removes only its own contribution.
 * Ranges never touch React's DOM; a mutation observer repaints once per frame
 * while rows stream or mount, and the marks drop with the query. Browsers
 * without the API show the list and the row landing only.
 *
 * The highlight rules hold only under `FIND_HOST_ATTRIBUTE`, so the page pays
 * for them only where a search is open. The attribute stays while the query or
 * the active match changes, because its change restyles the whole transcript.
 */

export const FIND_MATCH_HIGHLIGHT = "session-find-match";
export const FIND_ACTIVE_HIGHLIGHT = "session-find-active";
/** Marks a searched transcript; `src/styles.css` scopes the highlight rules to it. */
export const FIND_HOST_ATTRIBUTE = "data-session-find-highlights";

interface HostRanges {
  matches: Range[];
  active: Range[];
}

const hostRanges = new Map<string, HostRanges>();

function highlightRegistry(): HighlightRegistry | null {
  if (typeof CSS === "undefined" || !("highlights" in CSS) || typeof Highlight !== "function") {
    return null;
  }
  return CSS.highlights;
}

function paintUnion(registry: HighlightRegistry): void {
  const matches: Range[] = [];
  const actives: Range[] = [];
  for (const host of hostRanges.values()) {
    matches.push(...host.matches);
    actives.push(...host.active);
  }
  if (matches.length === 0) registry.delete(FIND_MATCH_HIGHLIGHT);
  else registry.set(FIND_MATCH_HIGHLIGHT, new Highlight(...matches));
  if (actives.length === 0) registry.delete(FIND_ACTIVE_HIGHLIGHT);
  else registry.set(FIND_ACTIVE_HIGHLIGHT, new Highlight(...actives));
}

export function useSessionFindHighlights(
  contentRef: RefObject<HTMLElement | null>,
  needles: readonly string[],
  activeMessageId: string | null
): void {
  const hostId = useId();
  const searching = needles.length > 0;
  useEffect(() => {
    const root = contentRef.current;
    if (!root || !searching) return undefined;
    root.setAttribute(FIND_HOST_ATTRIBUTE, "");
    return () => root.removeAttribute(FIND_HOST_ATTRIBUTE);
  }, [contentRef, searching]);
  // The list is new on each render. Its content decides when the marks change.
  const signature = JSON.stringify(needles);
  useEffect(() => {
    const registry = highlightRegistry();
    const root = contentRef.current;
    const wanted = JSON.parse(signature) as string[];
    if (!registry) return undefined;
    if (!root || wanted.length === 0) {
      hostRanges.delete(hostId);
      paintUnion(registry);
      return undefined;
    }
    let frame = 0;
    const paint = () => {
      frame = 0;
      hostRanges.set(hostId, collectFindRanges(root, wanted, activeMessageId));
      paintUnion(registry);
    };
    const schedule = () => {
      if (frame !== 0) return;
      frame = requestAnimationFrame(paint);
    };
    paint();
    const observer = new MutationObserver(schedule);
    observer.observe(root, { characterData: true, childList: true, subtree: true });
    return () => {
      observer.disconnect();
      if (frame !== 0) cancelAnimationFrame(frame);
      hostRanges.delete(hostId);
      paintUnion(registry);
    };
  }, [activeMessageId, contentRef, hostId, signature]);
}
