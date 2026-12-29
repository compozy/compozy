/**
 * The coarse values that React reads from the camera: the detail, a zoom step and the part of the
 * world to draw. They change a few times in a move, not on each frame.
 */
import type { Detail } from "../contract";
import type { Rect } from "./camera";
import { inside, scaled } from "./geometry";
import type { RestView } from "./hooks/use-rest-view";

export interface Readout {
  detail: Detail;
  /** The lowest zoom of the current step. Names that fit here fit in the whole step. */
  zoom: number;
  /** World rectangle to draw, larger than the screen. */
  window: Rect;
}

/** Below `mid` the children are dots. Above `near` a name also shows the activity. */
export const MID_ZOOM = 0.42;
const NEAR_ZOOM = 1.3;
/** A detail changes back only after the zoom moves this much past its limit. */
const HYSTERESIS = 0.08;
export const ZOOM_STEP = Math.log(1.12);

export function nextDetail(current: Detail | null, zoom: number): Detail {
  const mid = MID_ZOOM * (current === "far" ? 1 + HYSTERESIS : 1 - HYSTERESIS);
  const near = NEAR_ZOOM * (current === "near" ? 1 - HYSTERESIS : 1 + HYSTERESIS);
  if (current === null) {
    if (zoom < MID_ZOOM) return "far";
    return zoom < NEAR_ZOOM ? "mid" : "near";
  }
  if (zoom < mid) return "far";
  return zoom < near ? "mid" : "near";
}

/** False while React still draws an older pose of the camera, such as the one before the first fit. */
export function isCurrent({ zoom, window }: Readout, rest: RestView): boolean {
  const steps = Math.log(rest.zoom / zoom) / ZOOM_STEP;
  return steps > -0.01 && steps < 1.01 && inside(scaled(rest.view, 1 / rest.zoom), window);
}
