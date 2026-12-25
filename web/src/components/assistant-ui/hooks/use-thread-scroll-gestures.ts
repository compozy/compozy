import { type RefObject, useEffect } from "react";

import { isInNestedScroller, isRenderedAtScroll, trackRenderedOnScroll } from "@/lib/scroll-owner";

import {
  FOLLOW_REARM_BAND_PX,
  navigationKeyDirection,
  shouldMaintainEnd,
  wheelDirection,
} from "../timeline-scroll-anchoring";
import type { ThreadScrollStore } from "./thread-scroll-context";
import { navigationKeyTarget } from "./thread-scroll-landing";

/** How long the scroll that an input causes may take to reach the viewport. */
const INPUT_SCROLL_WINDOW_MS = 300;

/** Input that may still move the viewport; the move itself is what hands the viewport over. */
interface ExpectedMove {
  /** `null` when the input can move it either way (middle-button autoscroll). */
  direction: "up" | "down" | null;
  until: number;
}

interface TouchPoint {
  x: number;
  y: number;
}

/** The page sees the input before the row or the viewport it lands on. */
const PAGE_CAPTURE = { capture: true, passive: true };

/** The finger of a one-finger pan; two fingers pinch, which scrolls nothing. */
function panPoint(event: TouchEvent): TouchPoint | null {
  const touch = event.touches.length === 1 ? event.touches[0] : undefined;
  return touch === undefined ? null : { x: touch.clientX, y: touch.clientY };
}

/** How far the viewport is from the live edge. */
export function distanceFromEnd(viewport: HTMLElement): number {
  return viewport.scrollHeight - viewport.scrollTop - viewport.clientHeight;
}

/** Whether a middle press starts the browser's autoscroll: on a link it opens the link. */
function startsAutoscroll(event: PointerEvent): boolean {
  if (event.pointerType !== "mouse" || event.button !== 1) return false;
  return !(event.target instanceof Element && event.target.closest("a[href]"));
}

/** Pins the viewport to the live edge and records the write as ours. */
export function pinToEnd(viewport: HTMLDivElement, store: ThreadScrollStore): void {
  viewport.scrollTop = Math.max(0, viewport.scrollHeight - viewport.clientHeight);
  store.trigger.programmaticScrollApplied({ scrollTop: viewport.scrollTop });
}

/**
 * The reader's side of the scroll owner (ADR-007): wheel, touch, pointer, and
 * navigation keys are the only input that hands the viewport over or takes it
 * back. A scroll event alone never does — measurement and clamping move the
 * viewport too — so while following, a scroll off the end re-pins it. A
 * pointer held on the scroller (scrollbar drag, selection autoscroll) reports
 * the direction its scrolls move, so dragging back down can re-arm following;
 * only a press on the scrollbar gutter takes the viewport before it moves.
 *
 * Some input may move something else first, or nothing: a wheel, touch or key
 * inside a box that scrolls its own overflow, a Tab that moves focus, a middle
 * press that starts autoscroll. It takes the viewport only with the viewport's
 * next move in its direction. Focus the app moves itself is never the reader.
 */
export function useThreadScrollGestures(
  viewportRef: RefObject<HTMLDivElement | null>,
  store: ThreadScrollStore
): void {
  useEffect(() => {
    const viewport = viewportRef.current;
    if (!viewport) return undefined;
    const page = viewport.ownerDocument;
    const observeNavigation = (direction: "up" | "down") => {
      store.trigger.manualNavigationObserved({
        awayFromEnd: distanceFromEnd(viewport) > FOLLOW_REARM_BAND_PX,
        direction,
      });
    };
    let expected: ExpectedMove | null = null;
    let tabbedAt = Number.NEGATIVE_INFINITY;
    // Where the last scroll left the viewport: engines move it before the gesture event runs.
    let rest = { top: viewport.scrollTop, height: viewport.scrollHeight };
    const observeInput = (direction: "up" | "down", target: EventTarget | null) => {
      if (isInNestedScroller(target, viewport)) {
        expected = { direction, until: performance.now() + INPUT_SCROLL_WINDOW_MS };
        return;
      }
      expected = null;
      observeNavigation(direction);
    };
    /** Hands the viewport over when the move being observed is the one an input announced. */
    const observeExpectedMove = () => {
      if (expected === null || performance.now() > expected.until) return;
      const from = store.getSnapshot().context.programmaticScrollTop ?? rest.top;
      // A shrinking layout clamps the viewport without the reader.
      if (viewport.scrollTop === from || viewport.scrollHeight < rest.height) return;
      const direction = viewport.scrollTop > from ? "down" : "up";
      if (expected.direction === null || expected.direction === direction) {
        observeNavigation(direction);
      }
    };
    let lastTouch: TouchPoint | null = null;
    let heldPointerScrollTop: number | null = null;
    let heldPointerScrollHeight = 0;
    const handleWheel = (event: WheelEvent) => {
      const direction = wheelDirection(event);
      if (direction) observeInput(direction, event.target);
    };
    const handleTouchStart = (event: TouchEvent) => {
      lastTouch = panPoint(event);
    };
    const handleTouchMove = (event: TouchEvent) => {
      const from = lastTouch;
      lastTouch = panPoint(event);
      if (from === null || lastTouch === null || event.defaultPrevented) return;
      const down = lastTouch.y - from.y;
      if (down === 0 || Math.abs(lastTouch.x - from.x) > Math.abs(down)) return;
      // A finger moving down drags the content down: the reader is heading up.
      observeInput(down > 0 ? "up" : "down", event.target);
    };
    // A press on the scrollbar gutter is the reader taking the viewport. Any
    // other press (selecting text, a row control, an overlay scrollbar) takes
    // it only once the scrolls it drives move the viewport.
    const handlePointerDown = (event: PointerEvent) => {
      heldPointerScrollTop = viewport.scrollTop;
      heldPointerScrollHeight = viewport.scrollHeight;
      const onGutter =
        event.target === viewport &&
        event.clientX - viewport.getBoundingClientRect().left >= viewport.clientWidth;
      if (onGutter) observeNavigation("up");
      // Autoscroll goes on after the button is released, until the next input.
      if (startsAutoscroll(event)) {
        expected = { direction: null, until: Number.POSITIVE_INFINITY };
      }
    };
    const handlePointerRelease = () => {
      heldPointerScrollTop = null;
    };
    // Any press ends an autoscroll. Captured, so it runs before the viewport's own press.
    const endExpectedMove = () => {
      expected = null;
    };
    const handleAnyKeyDown = (event: KeyboardEvent) => {
      expected = null;
      const movesFocus = event.key === "Tab" && !event.altKey && !event.ctrlKey && !event.metaKey;
      tabbedAt = movesFocus ? performance.now() : Number.NEGATIVE_INFINITY;
    };
    // The browser scrolls the control that Tab focused into view: up, that is the reader's move.
    const handleFocusIn = () => {
      const now = performance.now();
      if (now - tabbedAt > INPUT_SCROLL_WINDOW_MS) return;
      expected = { direction: "up", until: now + INPUT_SCROLL_WINDOW_MS };
    };
    const handleKeyDown = (event: KeyboardEvent) => {
      const direction = navigationKeyDirection({
        key: event.key,
        shiftKey: event.shiftKey,
        defaultPrevented: event.defaultPrevented,
        target: navigationKeyTarget(event.target),
      });
      if (direction) observeInput(direction, event.target);
    };
    const handleScroll = () => {
      // A viewport that is not rendered reads as scrolled to its end (every box is 0): it says
      // nothing about the reader, so following neither arms nor re-pins from it.
      if (!isRenderedAtScroll(viewport)) return;
      if (heldPointerScrollTop !== null) {
        // A shrinking layout clamps the viewport without a reader gesture.
        const clamped = viewport.scrollHeight < heldPointerScrollHeight;
        if (viewport.scrollTop !== heldPointerScrollTop && !clamped) {
          observeNavigation(viewport.scrollTop > heldPointerScrollTop ? "down" : "up");
        }
        heldPointerScrollTop = viewport.scrollTop;
        heldPointerScrollHeight = viewport.scrollHeight;
      }
      observeExpectedMove();
      store.trigger.scrollObserved({
        atEnd: distanceFromEnd(viewport) <= FOLLOW_REARM_BAND_PX,
        scrollTop: viewport.scrollTop,
      });
      // No gesture moved the viewport off the end (estimates replaced by real
      // heights while a long transcript opens): following holds the end.
      if (
        shouldMaintainEnd(store.getSnapshot().context.ownership) &&
        distanceFromEnd(viewport) > 1
      ) {
        pinToEnd(viewport, store);
      }
      rest = { top: viewport.scrollTop, height: viewport.scrollHeight };
    };
    const releaseRenderTracking = trackRenderedOnScroll(viewport);
    viewport.addEventListener("wheel", handleWheel, { passive: true });
    viewport.addEventListener("touchstart", handleTouchStart, { passive: true });
    viewport.addEventListener("touchmove", handleTouchMove, { passive: true });
    viewport.addEventListener("pointerdown", handlePointerDown, { passive: true });
    page.addEventListener("pointerup", handlePointerRelease, { passive: true });
    page.addEventListener("pointercancel", handlePointerRelease, { passive: true });
    page.addEventListener("pointerdown", endExpectedMove, PAGE_CAPTURE);
    page.addEventListener("pointercancel", endExpectedMove, PAGE_CAPTURE);
    page.defaultView?.addEventListener("blur", endExpectedMove);
    page.addEventListener("keydown", handleAnyKeyDown, PAGE_CAPTURE);
    viewport.addEventListener("focusin", handleFocusIn);
    viewport.addEventListener("keydown", handleKeyDown);
    viewport.addEventListener("scroll", handleScroll, { passive: true });
    return () => {
      viewport.removeEventListener("wheel", handleWheel);
      viewport.removeEventListener("touchstart", handleTouchStart);
      viewport.removeEventListener("touchmove", handleTouchMove);
      viewport.removeEventListener("pointerdown", handlePointerDown);
      page.removeEventListener("pointerup", handlePointerRelease);
      page.removeEventListener("pointercancel", handlePointerRelease);
      page.removeEventListener("pointerdown", endExpectedMove, PAGE_CAPTURE);
      page.removeEventListener("pointercancel", endExpectedMove, PAGE_CAPTURE);
      page.defaultView?.removeEventListener("blur", endExpectedMove);
      page.removeEventListener("keydown", handleAnyKeyDown, PAGE_CAPTURE);
      viewport.removeEventListener("focusin", handleFocusIn);
      viewport.removeEventListener("keydown", handleKeyDown);
      viewport.removeEventListener("scroll", handleScroll);
      releaseRenderTracking();
    };
  }, [store, viewportRef]);
}
