/**
 * Where the amber markers stand on the edge of the view, for sessions that wait outside it. Each
 * side has one marker with the number of all sessions there.
 */
import type { Camera, Rect } from "./camera";
import { overlaps } from "./geometry";
import type { SceneSeat } from "./scene";

export const EDGE_SIDES = ["top", "right", "bottom", "left"] as const;
export type EdgeSide = (typeof EDGE_SIDES)[number];

export interface MarkerSpot {
  side: EdgeSide;
  /** Middle of the marker, in screen pixels. */
  x: number;
  y: number;
  /** Direction to the sessions, in radians. */
  angle: number;
  /** The sessions on this side, the nearest one first. */
  seats: readonly SceneSeat[];
}

const MARKER = { width: 50, height: 40 } as const;
/** Half of a marker and its distance to the edge. */
const PAD = 26;
/** One step along the edge away from something that is in the way. */
const STEP = 8;
const MAX_STEPS = 90;

const clamp = (value: number, min: number, max: number) =>
  Math.min(Math.max(min, max), Math.max(min, value));

export function markerRect({ x, y }: { x: number; y: number }): Rect {
  return { x: x - MARKER.width / 2, y: y - MARKER.height / 2, ...MARKER };
}

interface Outside {
  seat: SceneSeat;
  side: EdgeSide;
  /** Screen pixels from the edge. */
  far: number;
  x: number;
  y: number;
}

/** The side that a session is farthest beyond, or null while its body shows. */
function outsideOf(camera: Camera, seat: SceneSeat): Outside | null {
  const { x, y } = camera.toScreen({ x: seat.feet.x, y: seat.feet.y - seat.size / 2 });
  const { width, height } = camera.viewport;
  const beyond: Readonly<Record<EdgeSide, number>> = {
    top: -y,
    right: x - width,
    bottom: y - height,
    left: -x,
  };
  const side = EDGE_SIDES.reduce((most, next) => (beyond[next] > beyond[most] ? next : most));
  return beyond[side] > 0 ? { seat, side, far: beyond[side], x, y } : null;
}

/** `blocked` holds the controls over the map. */
export function markerSpots(
  camera: Camera,
  asking: readonly SceneSeat[],
  blocked: readonly Rect[]
): readonly MarkerSpot[] {
  const { width, height } = camera.viewport;
  const max = { x: width - PAD, y: height - PAD };
  const taken = [...blocked];
  const outside = asking.flatMap(seat => outsideOf(camera, seat) ?? []);
  return EDGE_SIDES.flatMap((side): MarkerSpot[] => {
    const here = outside.filter(item => item.side === side).toSorted((a, b) => a.far - b.far);
    if (here.length === 0) return [];
    const mean = {
      x: here.reduce((sum, item) => sum + item.x, 0) / here.length,
      y: here.reduce((sum, item) => sum + item.y, 0) / here.length,
    };
    const home = { x: clamp(mean.x, PAD, max.x), y: clamp(mean.y, PAD, max.y) };
    const upright = side === "left" || side === "right";
    // The nearest free place on the same edge, first to one side and then to the other.
    const free = Array.from({ length: MAX_STEPS }, (_, index) => {
      const step = Math.ceil(index / 2) * STEP * (index % 2 === 0 ? 1 : -1);
      return upright ? { x: home.x, y: home.y + step } : { x: home.x + step, y: home.y };
    }).find(
      at =>
        at.x >= PAD &&
        at.x <= max.x &&
        at.y >= PAD &&
        at.y <= max.y &&
        taken.every(rect => !overlaps(markerRect(at), rect))
    );
    const at = free ?? home;
    taken.push(markerRect(at));
    const angle = Math.atan2(mean.y - at.y, mean.x - at.x);
    return [{ side, ...at, angle, seats: here.map(item => item.seat) }];
  });
}
