/** How far the art of a home goes from the feet of its agent. */
import type { Point } from "./geometry";

/** Every drawn home has the same box, deck and walls. All points are from its top left corner. */
export const BOX = { width: 176, height: 165 };

/** World pixels for one pixel of the box. A row behind another one keeps its agents free. */
export const SCALE = 0.91;

/** Where the agent stands: the left part of the deck, so the window beside it stays free. */
export const FEET: Point = { x: 53, y: 123 };

/** The left end of the roof. Only the low deck is further to the left. */
const ROOF_LEFT = 31;

/** World pixels from the feet of the agent to the ends of its cabin and to the front of its deck. */
export const HOME_REACH = {
  top: FEET.y * SCALE,
  left: (FEET.x - ROOF_LEFT) * SCALE,
  right: (BOX.width - FEET.x) * SCALE,
  bottom: (BOX.height - FEET.y) * SCALE,
};
