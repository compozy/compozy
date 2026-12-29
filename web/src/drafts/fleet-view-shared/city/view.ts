/** What stands before what: buildings, characters and names of a block, on the plane of the screen. */
import { AGENT_LEADER_SIZE, AGENT_SIZE, CHILD_SIZE, LEADER_SIZE } from "../characters/poses";
import type { PlacePlan, Seat } from "../contract";
import {
  HALF_HEIGHT,
  HALF_WIDTH,
  NAME_DROP,
  onStreet,
  project,
  sideOf,
  type Point,
} from "./geometry";

export interface Box {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

export interface Block {
  seat: Seat;
  u: number;
  v: number;
  /** Half of the side, in grid units. */
  half: number;
  /** Middle of the roof and middle of the foot, in world pixels. */
  roof: Point;
  foot: Point;
  /** The character with its hands, and the name on the wall. Nothing covers them. */
  body: Box;
  name: Box;
  /** Everything that the building paints. */
  bounds: Box;
}

/** Half of a character, and of a name at a zoom of 80 %. World pixels. */
const BODY_HALF = 0.36;
const NAME = { half: 72, height: 30 };
/** A crown stands above the head. */
const CROWN = 14;

export const boxAt = (point: Point, [left, top, width, height]: readonly number[]): Box => ({
  left: point.x + left!,
  top: point.y + top!,
  right: point.x + left! + width!,
  bottom: point.y + top! + height!,
});

export const meets = (a: Box, b: Box): boolean =>
  a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;

/** The seats of a block in the order that the stage paints them. */
export function blocksOf(plan: PlacePlan): readonly Block[] {
  return plan.seats
    .map(seat => {
      const { u, v } = seat.at;
      const half = sideOf(seat) / 2;
      const leader = seat.kind === "leader";
      const small = seat.home ? AGENT_SIZE : CHILD_SIZE;
      const size = leader ? (seat.home ? AGENT_LEADER_SIZE : LEADER_SIZE) : small;
      const roof = project(seat.at);
      const foot = onStreet(u, v);
      const wide = half * 2 * HALF_WIDTH;
      const deep = half * 2 * HALF_HEIGHT;
      const drop = seat.home ? NAME_DROP.home : leader ? NAME_DROP.leader : NAME_DROP.child;
      return {
        seat,
        u,
        v,
        half,
        roof,
        foot,
        body: {
          left: roof.x - size * BODY_HALF,
          right: roof.x + size * BODY_HALF,
          top: roof.y - size - (leader ? CROWN : 0),
          bottom: roof.y,
        },
        name: {
          left: roof.x - NAME.half,
          right: roof.x + NAME.half,
          top: roof.y + drop,
          bottom: roof.y + drop + NAME.height,
        },
        bounds: {
          left: roof.x - wide,
          right: roof.x + wide,
          top: roof.y - deep,
          bottom: foot.y + deep,
        },
      };
    })
    .toSorted((a, b) => a.u + a.v - b.u - b.v || a.roof.x - b.roof.x);
}

/** True when the building stands between the owner and this point of the pavement. */
export function hides(block: Block, { x, y }: Point): boolean {
  const reach = block.half * 2;
  const aside = Math.abs(x - block.foot.x) / (reach * HALF_WIDTH);
  if (aside >= 1) return false;
  const edge = reach * HALF_HEIGHT * (1 - aside);
  return y < block.foot.y + edge && y > block.roof.y - edge;
}

/** True when a point on the ground is on the owner's side of a building. */
export function isBefore(u: number, v: number, block: Block): boolean {
  const [du, dv] = [u - block.u, v - block.v];
  if (du >= block.half || dv >= block.half)
    return du > -block.half && dv > -block.half ? true : du + dv > 0;
  return false;
}

/** Points along each line from a leader to its children. */
const LINE_STEPS = 9;

export function linePointsOf(blocks: readonly Block[]): readonly Point[] {
  const byId = new Map(blocks.map(block => [block.seat.id, block]));
  return blocks.flatMap(({ seat, roof }) => {
    const from = seat.parentSeatId === null ? undefined : byId.get(seat.parentSeatId)?.roof;
    if (!from) return [];
    return Array.from({ length: LINE_STEPS }, (_, index) => {
      const part = (index + 0.5) / LINE_STEPS;
      return { x: from.x + (roof.x - from.x) * part, y: from.y + (roof.y - from.y) * part };
    });
  });
}

export const holds = (box: Box, { x, y }: Point): boolean =>
  x > box.left && x < box.right && y > box.top && y < box.bottom;
