import type { Camera } from "@/systems/fleet";

/** The windows of a long day. The oldest one goes first. */
const WINDOW_LIMIT = 50;

/** The view of the map in each window. It lives until the page closes, like the window's scroll. */
const cameras = new Map<string, Camera>();

/** The camera of a window. The window shows List and comes back, and the map did not move. */
export function windowMapCamera(windowId: string, create: () => Camera): Camera {
  const known = cameras.get(windowId);
  if (known) return known;
  const camera = create();
  cameras.set(windowId, camera);
  for (const oldest of cameras.keys()) {
    if (cameras.size <= WINDOW_LIMIT) break;
    cameras.delete(oldest);
  }
  return camera;
}
