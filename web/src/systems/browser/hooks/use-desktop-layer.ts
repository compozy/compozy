import { useLayoutEffect, useState } from "react";
import { followPane } from "../lib/desktop-place";

/** A layer of the document that stays on the place of a pane of the window. */
export function useDesktopLayer(pane: HTMLElement | null) {
  const [layer, setLayer] = useState<HTMLElement | null>(null);
  useLayoutEffect(() => {
    if (layer && pane) return followPane(layer, pane);
  }, [layer, pane]);
  return [layer, setLayer] as const;
}
