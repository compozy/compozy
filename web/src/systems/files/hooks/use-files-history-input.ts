import type { KeyboardEvent, MouseEvent } from "react";

import { historyChord } from "../lib/files-shortcuts";
import type { UseFilesAppPlaceResult } from "./use-files-app-place";

/** The side buttons of a mouse, as `MouseEvent.button` numbers them. */
const SIDE_BUTTONS: Record<number, -1 | 1> = { 3: -1, 4: 1 };

/**
 * Back and Forward by keyboard and by mouse for the whole Files window. The chord goes on to the
 * shell when there is no step to take. A side button never does: the browser would leave the app.
 */
export function useFilesHistoryInput(
  place: Pick<UseFilesAppPlaceResult, "canGoBack" | "canGoForward" | "goBack" | "goForward">
) {
  const go = (delta: -1 | 1): boolean => {
    if (!(delta < 0 ? place.canGoBack : place.canGoForward)) return false;
    if (delta < 0) place.goBack();
    else place.goForward();
    return true;
  };
  return {
    onKeyDown: (event: KeyboardEvent<HTMLElement>) => {
      const delta = historyChord(event);
      if (delta !== null && !event.defaultPrevented && go(delta)) event.preventDefault();
    },
    onMouseDown: (event: MouseEvent<HTMLElement>) => {
      if (SIDE_BUTTONS[event.button]) event.preventDefault();
    },
    onMouseUp: (event: MouseEvent<HTMLElement>) => {
      const delta = SIDE_BUTTONS[event.button];
      if (!delta) return;
      event.preventDefault();
      go(delta);
    },
  };
}
