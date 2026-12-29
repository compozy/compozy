/** Everything in an office that is not a session. The same computer always gets the same things. */
import type { PlacePlan } from "../contract";
import { characterOf, viewOf, type RoomCharacter, type WindowView } from "./character";
import { FIRST_DESK } from "./desk-spot";
import { planFloor, type FloorPlan } from "./floor-plan";
import { isSameGround } from "./ground-key";
import { keepOut, platformShapes } from "./keep-out";
import { Cover } from "./shapes";
import { planWalls, type WallPlan } from "./wall-plan";

export interface Scenery {
  character: RoomCharacter;
  view: WindowView;
  walls: WallPlan;
  floor: FloorPlan;
}

function planScenery(plan: PlacePlan): Scenery {
  const character = characterOf(plan.computerId);
  // Without a session, the desk that waits for the first one needs its place.
  const seats = plan.seats.length === 0 ? platformShapes(FIRST_DESK) : keepOut(plan);
  const cover = new Cover(seats);
  const walls = planWalls(plan, character, cover);
  const floor = planFloor(plan, character, walls.along, cover);
  return { character, view: viewOf(plan.computerId), walls, floor };
}

/** The last scenery of each computer. An office that comes back into the view is not planned again. */
const planned = new Map<string, { plan: PlacePlan; scenery: Scenery }>();

export function sceneryOf(plan: PlacePlan): Scenery {
  const known = planned.get(plan.computerId);
  if (known && isSameGround(known.plan, plan)) return known.scenery;
  const scenery = planScenery(plan);
  planned.set(plan.computerId, { plan, scenery });
  return scenery;
}
