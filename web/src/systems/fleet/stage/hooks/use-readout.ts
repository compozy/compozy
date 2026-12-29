import type { Camera } from "../camera";
import { useState, useDeferredValue, useSyncExternalStore } from "react";
import { type Readout, ZOOM_STEP, nextDetail } from "../readout";

/** Screen pixels of one cell of the drawn window, and the margin around the screen. */
const CELL = 320;
const MARGIN = 160;

function read(camera: Camera, previous: Readout | null): Readout {
  const { zoom } = camera.pose;
  const step = Math.exp(Math.floor(Math.log(zoom) / ZOOM_STEP) * ZOOM_STEP);
  const cell = CELL / step;
  const view = camera.view(MARGIN);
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
    get: () => (current = read(camera, current)),
  };
}

export function useReadout(camera: Camera): Readout {
  const [store] = useState(() => createReadoutStore(camera));
  return useDeferredValue(useSyncExternalStore(store.subscribe, store.get, store.get));
}
