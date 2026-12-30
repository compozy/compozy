import type { Camera, MapRoom } from "@/systems/fleet";

/** The windows of a long day. The oldest one goes first. */
const WINDOW_LIMIT = 50;

/** The view of the map in each window. It lives until the page closes, like the window's scroll. */
const cameras = new Map<string, Camera>();
/** The room that each window shows. A window without one shows the whole map. */
const rooms = new Map<string, MapRoom>();

function keep<T>(memory: Map<string, T>, windowId: string, value: T): void {
  memory.set(windowId, value);
  for (const oldest of memory.keys()) {
    if (memory.size <= WINDOW_LIMIT) break;
    memory.delete(oldest);
  }
}

/** The camera of a window. The window shows List and comes back, and the map did not move. */
export function windowMapCamera(windowId: string, create: () => Camera): Camera {
  const known = cameras.get(windowId);
  if (known) return known;
  const camera = create();
  keep(cameras, windowId, camera);
  return camera;
}

export const windowMapRoom = (windowId: string): MapRoom | null => rooms.get(windowId) ?? null;

export function keepWindowMapRoom(windowId: string, room: MapRoom | null): void {
  if (room) keep(rooms, windowId, room);
  else rooms.delete(windowId);
}
