/** Where a desk stands. */
import type { GridPoint } from "../contract";
import { MARGIN, SEAT_PITCH } from "./iso";

/** Top left of a desk with a laptop, from the ground point. A monitor stands higher. */
export const DESK_SPOT = { child: { x: -55, y: -39 }, leader: { x: -68, y: -47 } } as const;

/** The desk of the first leader, before anybody works here. */
export const FIRST_DESK: GridPoint = {
  u: MARGIN + SEAT_PITCH / 2,
  v: MARGIN + SEAT_PITCH / 2,
  level: 0.5,
};
