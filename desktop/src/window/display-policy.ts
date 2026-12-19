import type { PersistedWindowState, Rectangle } from "./window-state-policy";

interface DisplayArea {
  id: number;
  workArea: Rectangle;
  scaleFactor: number;
}

function overlap(a: Rectangle, b: Rectangle) {
  const width = Math.min(a.x + a.width, b.x + b.width) - Math.max(a.x, b.x);
  const height = Math.min(a.y + a.height, b.y + b.height) - Math.max(a.y, b.y);
  return Math.max(0, width) * Math.max(0, height);
}

export function placeWindow(
  state: PersistedWindowState | null,
  displays: readonly DisplayArea[],
  primary: DisplayArea
) {
  let target = primary;
  let area = state ? overlap(state, primary.workArea) : 0;
  if (state)
    for (const display of displays) {
      const intersection = overlap(state, display.workArea);
      if (
        intersection > area ||
        (intersection > 0 && intersection === area && display.id === state.display_id)
      ) {
        area = intersection;
        target = display;
      }
    }
  const box = target.workArea;
  const minWidth = Math.min(900, box.width);
  const minHeight = Math.min(600, box.height);
  const saved =
    state && area > 0 && state.width >= minWidth && state.height >= minHeight ? state : null;
  const width = Math.min(saved?.width ?? 1280, box.width);
  const height = Math.min(saved?.height ?? 800, box.height);
  const x = saved
    ? Math.max(box.x, Math.min(saved.x, box.x + box.width - width))
    : box.x + Math.floor((box.width - width) / 2);
  const y = saved
    ? Math.max(box.y, Math.min(saved.y, box.y + box.height - height))
    : box.y + Math.floor((box.height - height) / 2);
  const same = saved && (saved.display_id === undefined || saved.display_id === target.id);
  return {
    bounds: { x, y, width, height },
    minWidth,
    minHeight,
    maximized: !!same && !!saved?.maximized,
    fullscreen: !!same && !!saved?.fullscreen,
  };
}
