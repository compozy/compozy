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
}

export const TabStripContext = React.createContext<TabStripContextValue>({
  tabStop: undefined,
  tabId: value => value,
});

const STOP_SELECTOR = "[data-tab-strip-stop]";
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
  return node.closest("[data-tab-strip-item]")?.querySelector<HTMLElement>(STOP_SELECTOR)?.dataset
    .tabStripStop;
}

function reveal(element: HTMLElement | undefined) {
  element?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
}

export interface UseTabStripOptions {
  stops: readonly TabStripStop[];
  activeStop: string | undefined;
  onEmptied: (() => void) | undefined;
}

/**
 * Roving focus for a strip: one tab stop, and arrows, Home and End move focus without a selection.
 * The stop is the active item while focus is elsewhere. When the item that holds focus leaves the
 * strip, focus goes to the next tab, then to the previous one, then to `onEmptied`. Focus that
 * already moved to another place is never taken back.
 */
export function useTabStrip({ stops, activeStop, onEmptied }: UseTabStripOptions) {
  const list = React.useRef<HTMLDivElement>(null);
  const strip = React.useId();
  // An id list separates its ids with spaces.
  const tabId = (value: string) => `${strip}-${encodeURIComponent(value)}`;
  const tabIds = stops.flatMap(stop => (stop.group ? [] : [tabId(stop.value)])).join(" ");
  const [roving, setRoving] = React.useState<string>();
  const focused = React.useRef<string | null>(null);
  const known = React.useRef(stops);
  const heirs = React.useRef<readonly string[] | null>(null);
  const emptied = React.useEffectEvent(() => onEmptied?.());

  const has = (value: string | undefined) => stops.some(stop => stop.value === value);
  const tabStop = [roving, activeStop, stops[0]?.value].find(has);

  // The host can name the active item before the strip has it.
  const activeShown = has(activeStop);
  React.useEffect(() => {
    if (activeShown) reveal(stopElement(list.current, activeStop));
  }, [activeStop, activeShown]);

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

  return { list, context: { tabStop, tabId }, tabIds, listProps };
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
