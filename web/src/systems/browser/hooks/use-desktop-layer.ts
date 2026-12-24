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

/** A layer for the line of a split, while one of the windows beside the line has a native page. */
export function useSeamLayer(windowIds: readonly string[]) {
  const native = useSyncExternalStore(watchDesktopSlots, () => holdsDesktopGuest(windowIds));
  const [line, setLine] = useState<HTMLElement | null>(null);
  const [layer, setLayer] = useState<HTMLElement | null>(null);
  const members = windowIds.join(" ");
  useLayoutEffect(() => {
    if (!line || !layer) return;
    // The line has a constant size. It moves when a window beside it gets another size.
    return followPane(layer, line, () =>
      Array.from(line.parentElement?.children ?? []).filter(part => part instanceof HTMLElement)
    );
  }, [line, layer, members]);
  return { native, setLine, setLayer };
}
