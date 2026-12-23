"use client";

import * as React from "react";

/** One item of a strip that the arrow keys reach, in strip order. */
export interface TabStripStop {
  value: string;
  /**
   * Set for the name of a group. The arrow keys reach each name, but a closed tab never leaves focus
   * on the name of an open group.
   */
  group?: "open" | "folded";
}

export interface TabStripContextValue {
  /** The strip's one tab stop. */
  tabStop: string | undefined;
  /** The element id of a tab. The tab list refers to its tabs by id. */
  tabId: (value: string) => string;
  /** The element id of the panel that shows the active tab. */
  panelId?: string;
}

export const TabStripContext = React.createContext<TabStripContextValue>({
  tabStop: undefined,
  tabId: value => value,
});

/** The element id of a tab in a strip with a `panelId`, for the panel's `aria-labelledby`. */
export function tabStripTabId(panelId: string, value: string): string {
  // An id list separates its ids with spaces.
  return `${panelId}-${encodeURIComponent(value)}`;
}

/** A tab names itself when the pointer rests on it, not while it passes. */
export const TOOLTIP_DELAY = 600;

/** Opens the item's context menu from the keyboard. macOS has no native event for the shortcut. */
export function openMenuFromKeyboard(event: React.KeyboardEvent<HTMLElement>): boolean {
  if (event.key !== "F10" || !event.shiftKey) return false;
  event.preventDefault();
  const { left, bottom } = event.currentTarget.getBoundingClientRect();
  event.currentTarget.dispatchEvent(
    new MouseEvent("contextmenu", {
      bubbles: true,
      cancelable: true,
      clientX: left,
      clientY: bottom,
    })
  );
  return true;
}

const STOP_SELECTOR = "[data-tab-strip-stop]";
const ITEM_SELECTOR = "[data-tab-strip-item]";
/** How long the menu of a closed tab may keep focus before the strip stops waiting for it. */
const MENU_WAIT_MS = 16;
const MENU_WAIT_LIMIT = 30;

const STEPS: Record<string, (at: number, last: number) => number> = {
  ArrowLeft: (at, last) => (at <= 0 ? last : at - 1),
  ArrowRight: (at, last) => (at >= last ? 0 : at + 1),
  Home: () => 0,
  End: (_, last) => last,
};

function stopElement(list: HTMLElement | null, value: string | undefined): HTMLElement | undefined {
  if (!list || value === undefined) return undefined;
  return [...list.querySelectorAll<HTMLElement>(STOP_SELECTOR)].find(
    element => element.dataset.tabStripStop === value
  );
}

/** The stop whose item holds `node`: its own button, or a button beside it such as Close. */
function stopValueOf(node: EventTarget): string | undefined {
  if (!(node instanceof Element)) return undefined;
  return node.closest(ITEM_SELECTOR)?.querySelector<HTMLElement>(STOP_SELECTOR)?.dataset
    .tabStripStop;
}

/** Shows the whole item of a stop, with the buttons beside it. */
function reveal(element: HTMLElement | undefined) {
  element?.closest(ITEM_SELECTOR)?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
}

/** The shortest scroll distance that shows the whole item. It is 0 for an item in view. */
function distanceToView(list: HTMLElement, item: Element): number {
  const { scrollLeft, scrollWidth, clientWidth } = list;
  const view = list.getBoundingClientRect();
  const box = item.getBoundingClientRect();
  // An edge that hides items also fades, and the scroll padding is the width of the fade.
  const fade = Number.parseFloat(getComputedStyle(list).scrollPaddingLeft) || 0;
  const start = box.left - view.left - (scrollLeft > 1 ? fade : 0);
  const end = box.right - view.right + (scrollLeft + clientWidth < scrollWidth - 1 ? fade : 0);
  const inside = start >= -1 && end <= 1;
  // An item that is wider than the view is in view when it fills the view.
  const fills = start <= 1 && end >= -1;
  if (inside || fills) return 0;
  return Math.abs(start) < Math.abs(end) ? start : end;
}

/**
 * Shows the active item when it changes. After that, an active item that is in view stays in view
 * when other items or the width of the strip change. The strip stays where the operator scrolled
 * it, and it does not move under a press or a drag.
 */
function useActiveInView(
  list: React.RefObject<HTMLElement | null>,
  activeStop: string | undefined,
  activeShown: boolean
) {
  const inView = React.useRef(false);
  const pressed = React.useRef(false);

  const distance = () => {
    const strip = list.current;
    const item = stopElement(strip, activeStop)?.closest(ITEM_SELECTOR);
    // A hidden strip has no width and tells nothing about the item.
    return strip && item && strip.clientWidth > 0 ? distanceToView(strip, item) : undefined;
  };
  const keep = React.useEffectEvent(() => {
    if (!inView.current || pressed.current) return;
    const left = distance();
    if (left) list.current?.scrollBy({ left, behavior: "instant" });
  });
  const look = React.useEffectEvent(() => {
    const left = distance();
    if (left !== undefined) inView.current = left === 0;
  });

  // Before paint, so that the active item does not leave the view for one frame.
  React.useLayoutEffect(() => {
    keep();
  });

  React.useEffect(() => {
    if (!activeShown) return;
    inView.current = true;
    // The end of a press shows an item that became active during the press.
    if (!pressed.current) reveal(stopElement(list.current, activeStop));
  }, [list, activeStop, activeShown]);

  React.useEffect(() => {
    const strip = list.current;
    if (!strip) return;
    const listeners = new AbortController();
    const { signal } = listeners;
    const release = () => {
      if (!pressed.current) return;
      pressed.current = false;
      keep();
    };
    const press = (event: PointerEvent) => {
      if (event.button === 0) pressed.current = true;
    };
    strip.addEventListener("scroll", () => look(), { signal, passive: true });
    strip.addEventListener("pointerdown", press, { signal });
    window.addEventListener("pointerup", release, { signal, capture: true });
    window.addEventListener("pointercancel", release, { signal, capture: true });
    const observer =
      typeof ResizeObserver === "undefined" ? null : new ResizeObserver(() => keep());
    observer?.observe(strip);
    return () => {
      listeners.abort();
      observer?.disconnect();
    };
  }, [list]);
}

export interface UseTabStripOptions {
  stops: readonly TabStripStop[];
  activeStop: string | undefined;
  onEmptied: (() => void) | undefined;
  panelId: string | undefined;
}

/**
 * Roving focus for a strip: one tab stop, and arrows, Home and End move focus without a selection.
 * The stop is the active item while focus is elsewhere. When the item that holds focus leaves the
 * strip, focus goes to the next tab, then to the previous one, then to `onEmptied`. Focus that
 * already moved to another place is never taken back.
 */
export function useTabStrip({ stops, activeStop, onEmptied, panelId }: UseTabStripOptions) {
  const list = React.useRef<HTMLDivElement>(null);
  const strip = React.useId();
  const tabId = (value: string) => tabStripTabId(panelId ?? strip, value);
  const tabIds = stops.flatMap(stop => (stop.group ? [] : [tabId(stop.value)])).join(" ");
  const [roving, setRoving] = React.useState<string>();
  const focused = React.useRef<string | null>(null);
  const known = React.useRef(stops);
  const heirs = React.useRef<readonly string[] | null>(null);
  const emptied = React.useEffectEvent(() => onEmptied?.());

  const has = (value: string | undefined) => stops.some(stop => stop.value === value);
  const tabStop = [roving, activeStop, stops[0]?.value].find(has);

  // The host can name the active item before the strip has it.
  useActiveInView(list, activeStop, has(activeStop));

  React.useEffect(() => {
    const previous = known.current;
    known.current = stops;
    const lost = focused.current;
    if (heirs.current === null && lost !== null && !stops.some(stop => stop.value === lost)) {
      const order = previous.map(stop => stop.value);
      const at = order.indexOf(lost);
      heirs.current = [...order.slice(at + 1), ...order.slice(0, Math.max(at, 0)).reverse()];
    }
    if (heirs.current === null) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let waits = 0;
    const handOff = () => {
      const holder = document.activeElement;
      // The menu that closed the tab can outlive it for a moment.
      if (holder?.closest('[role="menu"]') && waits < MENU_WAIT_LIMIT) {
        waits += 1;
        timer = setTimeout(handOff, MENU_WAIT_MS);
        return;
      }
      const order = heirs.current ?? [];
      heirs.current = null;
      focused.current = null;
      if (holder !== null && holder !== document.body) return;
      const open = new Set(stops.flatMap(stop => (stop.group === "open" ? [] : [stop.value])));
      const target = stopElement(
        list.current,
        order.find(value => open.has(value))
      );
      if (target) target.focus();
      else emptied();
    };
    handOff();
    return () => clearTimeout(timer);
  }, [stops]);

  const listProps = {
    onKeyDown: (event: React.KeyboardEvent<HTMLElement>) => {
      // Modified arrows belong to the shortcuts of the host.
      if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
      const step = STEPS[event.key];
      const current = stopValueOf(event.target);
      if (!step || current === undefined) return;
      const at = stops.findIndex(stop => stop.value === current);
      const next = stops[step(at, stops.length - 1)]?.value;
      const element = stopElement(list.current, next);
      if (!element) return;
      event.preventDefault();
      element.focus();
      reveal(element);
    },
    onFocus: (event: React.FocusEvent<HTMLElement>) => {
      const value = stopValueOf(event.target);
      if (value === undefined) return;
      focused.current = value;
      setRoving(value);
    },
    onBlur: (event: React.FocusEvent<HTMLElement>) => {
      const next = event.relatedTarget;
      if (next instanceof Element && event.currentTarget.contains(next)) return;
      setRoving(undefined);
      // A menu of the strip and an inactive window both give the focus back.
      const returns =
        next instanceof Element ? next.closest('[role="menu"]') !== null : !document.hasFocus();
      if (!returns && event.currentTarget.contains(event.target)) focused.current = null;
    },
  };

  return { list, context: { tabStop, tabId, panelId }, tabIds, listProps };
}

/** Marks the edges that hide items, so that the strip can fade there. */
export function useHiddenEdges(scroller: React.RefObject<HTMLElement | null>) {
  const measure = React.useEffectEvent(() => {
    const element = scroller.current;
    if (!element) return;
    const { scrollLeft, scrollWidth, clientWidth } = element;
    element.toggleAttribute("data-hidden-left", scrollLeft > 1);
    element.toggleAttribute("data-hidden-right", scrollLeft + clientWidth < scrollWidth - 1);
  });

  // An item that comes, goes or changes its width does not resize the scroller itself.
  React.useEffect(() => {
    measure();
  });

  React.useEffect(() => {
    const element = scroller.current;
    if (!element) return;
    const update = () => measure();
    element.addEventListener("scroll", update, { passive: true });
    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(update);
    observer?.observe(element);
    return () => {
      element.removeEventListener("scroll", update);
      observer?.disconnect();
    };
  }, [scroller]);
}
