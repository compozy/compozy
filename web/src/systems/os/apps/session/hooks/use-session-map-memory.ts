import { useState } from "react";

import type { Camera, PlaceStyleId } from "@/systems/fleet";

/** The view of the map in one window. It lives until the page closes, like the window's scroll. */
interface MapMemory {
  camera: Camera | null;
  styleId: PlaceStyleId;
}

/** The windows of a long day. The oldest one goes first. */
const WINDOW_LIMIT = 50;

const memories = new Map<string, MapMemory>();

function memoryOf(windowId: string): MapMemory {
  const known = memories.get(windowId);
  if (known) return known;
  const memory: MapMemory = { camera: null, styleId: "offices" };
  memories.set(windowId, memory);
  for (const oldest of memories.keys()) {
    if (memories.size <= WINDOW_LIMIT) break;
    memories.delete(oldest);
  }
  return memory;
}

/** The camera of a window. The window shows List and comes back, and the map did not move. */
export function windowMapCamera(windowId: string, create: () => Camera): Camera {
  const memory = memoryOf(windowId);
  memory.camera ??= create();
  return memory.camera;
}

/** The place style of a window. S36 replaces it with the preference for all windows. */
export function useMapStyleId(windowId: string): [PlaceStyleId, (id: PlaceStyleId) => void] {
  const [styleId, setStyleId] = useState(() => memoryOf(windowId).styleId);
  return [
    styleId,
    id => {
      memoryOf(windowId).styleId = id;
      setStyleId(id);
    },
  ];
}
