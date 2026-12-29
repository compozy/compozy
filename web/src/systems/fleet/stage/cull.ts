/** Which places and characters have a node in the page. */
import type { Rect } from "./camera";
import { grown, overlaps } from "./geometry";
import type { Scene, ScenePlace, SceneSeat } from "./scene";

/** World pixels around a place, or around a seat, that its art and its name can use. */
const SEAT_REACH = 120;

/**
 * World pixels that the drawn window can add around the view. With `SEAT_REACH` this is one place
 * width, so no character farther outside than that has a node.
 */
export const windowReach = (scene: Scene) => Math.max(0, scene.widest - SEAT_REACH);

const isNear = (rect: Rect, window: Rect) => overlaps(grown(rect, SEAT_REACH), window);

export interface ShownPlace {
  place: ScenePlace;
  seats: readonly SceneSeat[];
}

/** `kept` holds the seats with the focus. They stay, so a flight does not take the focus away. */
export function shownPlaces(
  scene: Scene,
  window: Rect,
  kept: ReadonlySet<string>
): readonly ShownPlace[] {
  return scene.places.flatMap(place => {
    const near = isNear(place.bounds, window);
    const seats = place.seats.filter(
      ({ id, ground }) =>
        kept.has(id) || (near && isNear({ x: ground.x, y: ground.y, width: 0, height: 0 }, window))
    );
    return near || seats.length > 0 ? [{ place, seats }] : [];
  });
}
