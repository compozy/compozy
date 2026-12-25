import { useLayoutEffect, useState, useSyncExternalStore } from "react";
import { holdsDesktopGuest, watchDesktopSlots } from "../lib/desktop-guest-layer";
import { followPane } from "../lib/desktop-place";

/** A layer of the document that stays on the place of a pane of the window. */
export function useDesktopLayer(pane: HTMLElement | null) {
  const [layer, setLayer] = useState<HTMLElement | null>(null);
  useLayoutEffect(() => {
    if (layer && pane) return followPane(layer, pane);
  }, [layer, pane]);
  return [layer, setLayer] as const;
}

/** A ref that gives the focus of a removed element to the element that replaces it. */
function focusKeeper() {
  let focused = false;
  return (element: HTMLElement) => {
    if (focused && document.activeElement === document.body) element.focus({ preventScroll: true });
    focused = false;
    // React runs this cleanup before it removes the element from the document.
    return () => {
      focused = document.activeElement === element;
    };
  };
}

/** Keeps the focus of an element when React replaces it with an element that has the same ref. */
export function useKeptFocus() {
  const [keepFocus] = useState(focusKeeper);
  return keepFocus;
}

/** A layer for the line of a split, while one of the windows beside the line has a native page. */
export function useSeamLayer(windowIds: readonly string[]) {
  const native = useSyncExternalStore(watchDesktopSlots, () => holdsDesktopGuest(windowIds));
  const [line, setLine] = useState<HTMLElement | null>(null);
  const [layer, setLayer] = useState<HTMLElement | null>(null);
  const keepFocus = useKeptFocus();
  const members = windowIds.join(" ");
  useLayoutEffect(() => {
    if (!line || !layer) return;
    // The line has a constant size. It moves when a window beside it gets another size.
    return followPane(layer, line, () =>
      Array.from(line.parentElement?.children ?? []).filter(part => part instanceof HTMLElement)
    );
  }, [line, layer, members]);
  return { native, setLine, setLayer, keepFocus };
}
