/**
 * The ground of each place on the screen: its floor and the art that stands behind the floor. Words
 * and cards of one place stay off the ground of the others.
 */
import type { Rect } from "./camera";
import { overlaps, scaled } from "./geometry";
import type { Scene } from "./scene";

export interface PlaceGround {
  computerId: string;
  /** The box around the floor, in screen pixels with the world origin as zero. */
  floor: Rect;
  /** Screen pixels of the art above the floor, such as a wall. */
  rise: number;
}

export function groundsOf(scene: Scene, zoom: number): readonly PlaceGround[] {
  return scene.places.map(({ plan, floor, artRise }) => ({
    computerId: plan.computerId,
    floor: scaled(floor, zoom),
    rise: artRise * zoom,
  }));
}

/** Points of a rectangle that the share reads, in columns and rows. */
const COLUMNS = 9;
const ROWS = 5;

/** The part of `rect` that lies on the ground, from 0 to 1. The corners of its box are free. */
export function shareOn(rect: Rect, { floor, rise }: Pick<PlaceGround, "floor" | "rise">): number {
  const box = { ...floor, y: floor.y - rise, height: floor.height + rise };
  if (floor.width === 0 || floor.height === 0 || !overlaps(rect, box)) return 0;
  const half = { x: floor.width / 2, y: floor.height / 2 };
  const center = { x: floor.x + half.x, y: floor.y + half.y };
  let count = 0;
  for (let column = 0; column < COLUMNS; column += 1) {
    const x = rect.x + (rect.width * (column + 0.5)) / COLUMNS;
    const across = Math.abs(x - center.x) / half.x;
    for (let row = 0; row < ROWS; row += 1) {
      const y = rect.y + (rect.height * (row + 0.5)) / ROWS;
      // The art goes straight up from the two edges behind the floor.
      const down = y < center.y ? Math.max(0, center.y - y - rise) : y - center.y;
      if (across + down / half.y < 1) count += 1;
    }
  }
  return count / (COLUMNS * ROWS);
}

/** The parts of `rect` on the ground of every place but its own. */
export function strangeShare(rect: Rect, grounds: readonly PlaceGround[], ownId: string): number {
  return grounds.reduce(
    (sum, ground) => (ground.computerId === ownId ? sum : sum + shareOn(rect, ground)),
    0
  );
}
