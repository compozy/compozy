import { observeElementOffset, type VirtualItem, type Virtualizer } from "@tanstack/react-virtual";
import { type RefObject, useEffect, useRef } from "react";

import {
  isRenderedAtScroll,
  isRenderedElement,
  SCROLL_RESTORE_EVENT,
  trackRenderedOnScroll,
} from "@/lib/scroll-owner";

import type { ThreadScrollStore } from "./thread-scroll-context";
import { threadScrollMode } from "./thread-scroll-store";
import { pinToEnd } from "./use-thread-scroll-gestures";

/** Frames the resumed row is held in place while the rows re-measure after a show. */
const RESUME_MAX_FRAMES = 60;
/** Consecutive frames the resumed row must rest before the hold ends early. */
const RESUME_STABLE_FRAMES = 4;

/** The appearance variables the shell writes on the root: text size, font, tracking. */
const USER_APPEARANCE_PREFIX = "--user-";

/**
 * What lays the transcript's text out: the viewport's width and the text appearance the shell
 * writes on the root element. A change in either reflows rows; a theme change does not.
 */
function textLayoutOf(viewport: HTMLElement): string {
  const root = viewport.ownerDocument.documentElement.style;
  let layout = `${viewport.clientWidth}`;
  for (let index = 0; index < root.length; index += 1) {
    const name = root.item(index);
    if (!name.startsWith(USER_APPEARANCE_PREFIX)) continue;
    layout += `|${name}:${root.getPropertyValue(name)}`;
  }
  return layout;
}

/** The element under the viewport's top edge and how far into it that edge is. */
interface TextAnchor {
  element: Element;
  /** In pixels: kept while the text layout is unchanged (the element only grew below). */
  depth: number;
  /** As a share of its height: kept after a reflow. */
  share: number;
}

/**
 * The text the reader is on: the element under the viewport's top edge. Text appended below it
 * does not move it, and a reflow moves it with its own lines, so it keeps the reader's place
 * through both; a row-level anchor cannot tell them apart. `null` where hit testing is absent.
 */
function textAnchorAt(viewport: HTMLElement): TextAnchor | null {
  const document = viewport.ownerDocument;
  if (typeof document.elementFromPoint !== "function") return null;
  const box = viewport.getBoundingClientRect();
  const hit = document.elementFromPoint(box.left + box.width / 2, box.top + 1);
  if (hit === null || hit === viewport || !viewport.contains(hit)) return null;
  const rect = hit.getBoundingClientRect();
  if (rect.height <= 0) return null;
  const depth = Math.max(0, box.top - rect.top);
  return { element: hit, depth, share: Math.min(1, depth / rect.height) };
}

/**
 * Where the text anchor puts the viewport now; `null` once its element left or lost its box.
 * `reflowed`: the text layout changed since it was read, so the depth is kept as a share.
 */
function textTargetOf(viewport: HTMLElement, text: TextAnchor, reflowed: boolean): number | null {
  if (!text.element.isConnected || !viewport.contains(text.element)) return null;
  const rect = text.element.getBoundingClientRect();
  if (rect.height <= 0) return null;
  const box = viewport.getBoundingClientRect();
  const depth = reflowed ? text.share * rect.height : Math.min(text.depth, rect.height);
  return viewport.scrollTop + rect.top - box.top + depth;
}

/** The row at the viewport's top edge, how far into it the reader is, and the raw offset. */
interface ReadingAnchor {
  key: VirtualItem["key"];
  /** The reader's depth into the row in pixels: kept when the row only grew (a reply streamed). */
  depth: number;
  /** The same depth as a share of the row's height: kept when the text layout reflowed the row. */
  fraction: number;
  /** The text layout when read (`textLayoutOf`). */
  layout: string;
  /** The viewport's offset when read: the place when the row left the list while hidden. */
  top: number;
  /** The text under the top edge, preferred over the row's measurements while it is mounted. */
  text: TextAnchor | null;
}

/**
 * The virtualizer's offset, except while the viewport is not rendered: a hidden scroller reports
 * 0, and taking that as the reader's offset would move the rendered range to the top and unmount
 * the rows the reader was on.
 */
export function observeRenderedElementOffset(
  instance: Virtualizer<HTMLDivElement, HTMLDivElement>,
  publish: (offset: number, isScrolling: boolean) => void
): (() => void) | undefined {
  const viewport = instance.scrollElement;
  // Scroll events (`isScrolling`) share the transcript's one walk per event; the settle reports
  // that follow them walk on their own.
  const releaseRenderTracking = viewport === null ? undefined : trackRenderedOnScroll(viewport);
  const stopObserving = observeElementOffset(instance, (offset, isScrolling) => {
    if (viewport !== null) {
      const rendered = isScrolling ? isRenderedAtScroll(viewport) : isRenderedElement(viewport);
      if (!rendered) return;
    }
    publish(offset, isScrolling);
  });
  return () => {
    stopObserving?.();
    releaseRenderTracking?.();
  };
}

/**
 * Where the transcript resumes when its pane is rendered again (after a tab switch, a move into
 * a split, a collapsed switcher). Following pins the end again; a turn that started while the
 * pane was hidden gets its new-turn anchor (`placeTurn`); otherwise the row the reader was on
 * returns under the top edge. The text element that was under the edge is put back there, so
 * neither a reply that grew below the reader nor a width or text-size reflow moves the text in
 * view. Without that element (it unmounted), the row's measurements decide: the same pixel depth
 * at the same text layout, the same share of the row after a reflow. The rows re-measure over
 * the next frames (a new width, rows that mounted on show) and the virtualizer compensates for
 * them, so the row is held there until it rests, for at most {@link RESUME_MAX_FRAMES}, or until
 * the reader's gesture, a move no re-measure explains, a mode change, or the controller's own
 * move (a message jump, an older page landing: the returned `endHold`). A row that left the list
 * while hidden falls back to the raw offset. The pane host announces the show with
 * {@link SCROLL_RESTORE_EVENT} before the frame paints, and leaves this viewport's offsets to it.
 */
export function useThreadScrollResume(
  viewportRef: RefObject<HTMLDivElement | null>,
  virtualizer: Virtualizer<HTMLDivElement, HTMLDivElement>,
  store: ThreadScrollStore,
  placeTurn: RefObject<(viewport: HTMLDivElement) => boolean>
): RefObject<() => void> {
  const endHold = useRef<() => void>(() => undefined);
  useEffect(() => {
    const viewport = viewportRef.current;
    if (!viewport) return undefined;
    let anchor: ReadingAnchor | null = null;
    let frame = 0;
    let holding = false;
    /** The offset and content size the hold last left: a move off it with no growth is not ours. */
    let held = { top: 0, size: 0 };
    const release = () => {
      holding = false;
      cancelAnimationFrame(frame);
    };
    const readAnchor = () => {
      if (holding) {
        // The hold's own writes and the virtualizer's compensation for re-measured rows are not
        // the reader's; any other move (autoscroll, assistive tech, a scrollbar drag) is.
        const moved = Math.abs(viewport.scrollTop - held.top) >= 1;
        if (!moved || virtualizer.getTotalSize() !== held.size) return;
        release();
      }
      const top = viewport.scrollTop;
      const item = virtualizer.getVirtualItemForOffset(top);
      if (item === undefined) {
        anchor = null;
        return;
      }
      const depth = Math.max(0, top - item.start);
      const fraction = item.size > 0 ? Math.min(1, depth / item.size) : 0;
      anchor = {
        key: item.key,
        depth,
        fraction,
        layout: textLayoutOf(viewport),
        top,
        // Following resumes at the end, so the hit test (a forced layout) is left out while every
        // streamed line scrolls the viewport.
        text:
          threadScrollMode(store.getSnapshot().context) === "following-end"
            ? null
            : textAnchorAt(viewport),
      };
    };
    const read = () => {
      if (isRenderedElement(viewport)) readAnchor();
    };
    const readOnScroll = () => {
      if (isRenderedAtScroll(viewport)) readAnchor();
    };
    /** Where the anchored row puts the viewport now, by its current measurement. */
    const targetOf = (reading: ReadingAnchor): number => {
      // Same text layout: the text above the reader did not move, whatever was appended below.
      const reflowed = textLayoutOf(viewport) !== reading.layout;
      const text = reading.text === null ? null : textTargetOf(viewport, reading.text, reflowed);
      if (text !== null) return text;
      const item = virtualizer.measurementsCache.find(entry => entry.key === reading.key);
      if (item === undefined) return reading.top;
      if (!reflowed) {
        return item.start + Math.min(reading.depth, item.size);
      }
      return item.start + reading.fraction * item.size;
    };
    const place = (reading: ReadingAnchor): boolean => {
      const top = targetOf(reading);
      if (Math.abs(viewport.scrollTop - top) < 1) return false;
      viewport.scrollTop = top;
      store.trigger.programmaticScrollApplied({ scrollTop: viewport.scrollTop });
      return true;
    };
    const settle = () => {
      held = { top: viewport.scrollTop, size: virtualizer.getTotalSize() };
    };
    /** Re-applies `step` each frame until the viewport rests; `step` places it. */
    const hold = (step: () => void) => {
      release();
      holding = true;
      settle();
      const mode = threadScrollMode(store.getSnapshot().context);
      let frames = 0;
      let stable = 0;
      const tick = () => {
        frames += 1;
        if (!isRenderedElement(viewport)) return release();
        // A new turn or a jump to the end owns the viewport from here on.
        if (threadScrollMode(store.getSnapshot().context) !== mode) return release();
        const before = viewport.scrollTop;
        step();
        settle();
        stable = Math.abs(viewport.scrollTop - before) >= 1 ? 0 : stable + 1;
        if (stable >= RESUME_STABLE_FRAMES || frames >= RESUME_MAX_FRAMES) {
          // The place it rests on is the reader's now: the next show resumes from it.
          release();
          read();
          return;
        }
        frame = requestAnimationFrame(tick);
      };
      frame = requestAnimationFrame(tick);
    };
    const resume = () => {
      if (!isRenderedElement(viewport)) return;
      release();
      const mode = threadScrollMode(store.getSnapshot().context);
      if (mode === "following-end") {
        pinToEnd(viewport, store);
        return;
      }
      // A turn that started while hidden is placed, and held while its rows re-measure.
      if (mode === "anchoring-new-turn" && placeTurn.current(viewport)) {
        hold(() => void placeTurn.current(viewport));
        return;
      }
      const reading = anchor;
      if (reading === null) return;
      place(reading);
      hold(() => void place(reading));
    };
    endHold.current = release;
    const releaseRenderTracking = trackRenderedOnScroll(viewport);
    read();
    viewport.addEventListener("scroll", readOnScroll, { passive: true });
    viewport.addEventListener(SCROLL_RESTORE_EVENT, resume);
    // The reader's input ends a hold still settling.
    viewport.addEventListener("wheel", release, { passive: true });
    viewport.addEventListener("pointerdown", release, { passive: true });
    viewport.addEventListener("keydown", release, { passive: true });
    viewport.addEventListener("touchstart", release, { passive: true });
    return () => {
      release();
      endHold.current = () => undefined;
      viewport.removeEventListener("scroll", readOnScroll);
      viewport.removeEventListener(SCROLL_RESTORE_EVENT, resume);
      viewport.removeEventListener("wheel", release);
      viewport.removeEventListener("pointerdown", release);
      viewport.removeEventListener("keydown", release);
      viewport.removeEventListener("touchstart", release);
      releaseRenderTracking();
    };
  }, [placeTurn, store, viewportRef, virtualizer]);
  return endHold;
}
