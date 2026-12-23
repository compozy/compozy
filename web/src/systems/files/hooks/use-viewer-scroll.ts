import type { UIEvent } from "react";
import { useEffect, useEffectEvent, useRef } from "react";

/** How long a scroll must rest before its position is saved. */
const REST_MS = 200;
/** Frames that a restored position must hold: the viewer lays out and jumps to its line late. */
const HOLD_FRAMES = 6;
/** How long to insist once the content can scroll, and how long to wait for the content at all. */
const INSIST_MS = 3_000;
const WAIT_MS = 15_000;

/** The viewer's own scroller: the first `overflow-auto` box that has something to scroll. */
function viewerScroller(frame: HTMLElement | null): HTMLElement | undefined {
  const boxes = frame?.querySelectorAll<HTMLElement>(".overflow-auto") ?? [];
  return [...boxes].find(box => box.scrollHeight > box.clientHeight + 1);
}

export interface UseViewerScrollOptions {
  /** The view on screen; a new one starts at `restoreTop`. */
  nonce: number | null;
  restoreTop: number | undefined;
  onScrolled: ((nonce: number, top: number) => void) | undefined;
}

/**
 * Keeps the scroll position of each view: it reports where a scroll came to rest, and it returns a
 * view that comes back to its position. The operator's own input always ends the return.
 */
export function useViewerScroll({ nonce, restoreTop, onScrolled }: UseViewerScrollOptions) {
  const frame = useRef<HTMLDivElement>(null);
  const pending = useRef<{ nonce: number; top: number } | null>(null);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const returning = useRef(false);

  const settle = (report: typeof onScrolled) => {
    clearTimeout(timer.current);
    const last = pending.current;
    pending.current = null;
    if (last) report?.(last.nonce, last.top);
  };
  // A view that goes away reports the scroll that did not come to rest.
  const leave = useEffectEvent(() => settle(onScrolled));
  useEffect(() => () => leave(), [nonce]);

  useEffect(() => {
    const box = frame.current;
    if (nonce === null || restoreTop === undefined || !box) return;
    const input = new AbortController();
    const started = performance.now();
    let found: number | undefined;
    let held = 0;
    let request = 0;
    const stop = () => {
      cancelAnimationFrame(request);
      input.abort();
      returning.current = false;
    };
    const hold = () => {
      const now = performance.now();
      const scroller = viewerScroller(box);
      if (scroller) {
        if (found === undefined) found = now;
        if (Math.abs(scroller.scrollTop - restoreTop) <= 1) held += 1;
        else {
          held = 0;
          scroller.scrollTop = restoreTop;
        }
      }
      const late = found === undefined ? now - started > WAIT_MS : now - found > INSIST_MS;
      if (held >= HOLD_FRAMES || late) stop();
      else request = requestAnimationFrame(hold);
    };
    returning.current = true;
    for (const type of ["wheel", "touchstart", "pointerdown", "keydown"]) {
      box.addEventListener(type, stop, { capture: true, passive: true, signal: input.signal });
    }
    hold();
    return stop;
  }, [nonce, restoreTop]);

  const onScrollCapture = (event: UIEvent<HTMLElement>) => {
    const scroller = event.target;
    if (nonce === null || !onScrolled || returning.current) return;
    if (!(scroller instanceof HTMLElement) || scroller !== viewerScroller(frame.current)) return;
    pending.current = { nonce, top: Math.round(scroller.scrollTop) };
    clearTimeout(timer.current);
    timer.current = setTimeout(() => settle(onScrolled), REST_MS);
  };

  return { frame, onScrollCapture };
}
