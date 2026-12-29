/** Everything in an office that is not a session. The same computer always gets the same things. */
import type { PlacePlan, Seat } from "../contract";
import { characterOf, viewOf, type RoomCharacter, type WindowView } from "./character";
import { planFloor, type FloorPlan } from "./floor-plan";
import { keepOut, platformShapes } from "./keep-out";
import { Cover } from "./shapes";
import { planWalls, type WallPlan } from "./wall-plan";

export interface Scenery {
  character: RoomCharacter;
  view: WindowView;
  walls: WallPlan;
  floor: FloorPlan;
}

/** `free` is the place of a desk that waits for the first session. */
export function planScenery(plan: PlacePlan, free: Seat["at"] | null): Scenery {
  const character = characterOf(plan.computerId);
  const cover = new Cover([...keepOut(plan), ...(free ? platformShapes(free) : [])]);
  const walls = planWalls(plan, character, cover);
  const floor = planFloor(plan, character, walls.along, cover);
  return { character, view: viewOf(plan.computerId), walls, floor };
}
