import { useDeferredValue, useState, useSyncExternalStore } from "react";

import type { Camera } from "../camera";
import { nextDetail, ZOOM_STEP, type Readout } from "../readout";

/** The most screen pixels of one cell of the drawn window, and of the margin around the screen. */
const CELL = 320;
const MARGIN = 160;
/** Smaller cells would render again for almost every step of a drag. */
const LEAST_CELL = 64;

/** `reach`: the most world pixels between the view and the edge of the drawn window. */
function read(camera: Camera, previous: Readout | null, reach: number): Readout {
  const { zoom } = camera.pose;
  const step = Math.exp(Math.floor(Math.log(zoom) / ZOOM_STEP) * ZOOM_STEP);
  // The margin and one cell together stay inside the reach.
  const half = Math.max(LEAST_CELL, (reach * step) / 2);
  const cell = Math.min(CELL, half) / step;
  const view = camera.view(Math.min(MARGIN, half));
  const x = Math.floor(view.x / cell) * cell;
  const y = Math.floor(view.y / cell) * cell;
  const window = {
    x,
    y,
    width: Math.ceil((view.x + view.width) / cell) * cell - x,
    height: Math.ceil((view.y + view.height) / cell) * cell - y,
  };
  const next = { detail: nextDetail(previous?.detail ?? null, zoom), zoom: step, window };
  const same =
    previous !== null &&
    previous.detail === next.detail &&
    previous.zoom === next.zoom &&
    previous.window.x === window.x &&
    previous.window.y === window.y &&
    previous.window.width === window.width &&
    previous.window.height === window.height;
  return same ? previous : next;
}

/**
 * `get` reads the camera itself. The map fits the camera before React subscribes, and with reduced
 * motion no later move would correct an old value.
 */
function createReadoutStore(camera: Camera) {
  let current: Readout | null = null;
  return {
    subscribe: camera.subscribe,
    get: (reach: number) => (current = read(camera, current, reach)),
  };
}

export function useReadout(camera: Camera, reach: number): Readout {
  const [store] = useState(() => createReadoutStore(camera));
  const get = () => store.get(reach);
  return useDeferredValue(useSyncExternalStore(store.subscribe, get, get));
}
