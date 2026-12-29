/**
 * Every thing on the pavement of a block, and who paints it. A thing in front of a building waits
 * for that building: its seat paints it. The ground paints the others.
 */
import type { PlacePlan } from "../contract";
import { onStreet, type Point } from "./geometry";
import { PROP_BOXES, type PropName } from "./prop-boxes";
import { pick, share } from "./stable";
import { themeOf } from "./themes";
import {
  blocksOf,
  boxAt,
  holds,
  isBefore,
  linePointsOf,
  meets,
  type Block,
  type Box,
} from "./view";
import { turnName, type Motion } from "./zone-kit";
import { zonesOf } from "./zones";

export interface SceneryItem {
  key: string;
  name: PropName;
  at: Point;
  /** The far view shows it too. */
  tall: boolean;
  motion?: Motion;
  /** It stands along the second side of the grid. */
  turned?: boolean;
}

export interface Scenery {
  ground: readonly SceneryItem[];
  /** The things that each seat paints in front of its building. */
  bySeat: ReadonlyMap<string, readonly SceneryItem[]>;
}

interface Candidate {
  key: string;
  name: PropName;
  u: number;
  v: number;
  up: number;
  tall: boolean;
  /** Part of a zone. Other things keep away from it. */
  zone: boolean;
  motion?: Motion;
  turned?: boolean;
}

/** Grid units between two spots, and from the curb to the first one. */
const STEP = 0.95;
const EDGE = 0.27;
/** How many of the free spots have something: along the curb, and inside the block. */
const FILLED = { curb: 0.82, inside: 0.6 };
/** How many of the things along the curb are trees. */
const TREES = 0.5;
/** How far a thing stands from the middle of its spot, so the trees make no rows. */
const DRIFT = 0.22;
/** From a wall to the middle of a thing, and along the wall. Grid units. */
const WALL = { out: 0.22, along: [-0.6, 0.02, 0.62], filled: 0.62 };
const SEEDS = { spot: 31, kind: 12, tree: 77, u: 3, v: 8, wall: 44, item: 58 };
/** Screen width of one grid unit of ground, for the room that a thing needs. */
const UNIT = 84;
/** Loops that one block can have, together with its traffic. */
const LOOPS = 2;

const roomOf = (name: PropName) => Math.min(0.5, (PROP_BOXES[name][2] / UNIT) * 0.42);
const hasSides = (name: PropName) => name.endsWith("-u");

function zoneThings(plan: PlacePlan): readonly Candidate[] {
  return zonesOf(plan).flatMap(zone =>
    zone.things.map((item, index) => ({
      key: `${zone.key}:${index}`,
      name: item.name,
      u: item.u,
      v: item.v,
      up: item.up ?? 0,
      tall: item.tall ?? false,
      zone: true,
      motion: item.motion,
      turned: zone.turned,
    }))
  );
}

/** Trees, lamps and small things on a loose grid, denser along the curb. */
function streetThings(plan: PlacePlan): readonly Candidate[] {
  const theme = themeOf(plan.computerId);
  const things: Candidate[] = [];
  const cols = Math.round((plan.width - EDGE * 2) / STEP);
  const rows = Math.round((plan.depth - EDGE * 2) / STEP);
  for (let col = 0; col <= cols; col += 1) {
    for (let row = 0; row <= rows; row += 1) {
      const key = `${plan.computerId}:${col}:${row}`;
      const edge = col === 0 || row === 0 || col === cols || row === rows;
      if (share(key, SEEDS.spot) > (edge ? FILLED.curb : FILLED.inside)) continue;
      const drift = (seed: number) => (share(key, seed) - 0.5) * DRIFT;
      const along = { u: (plan.width - EDGE * 2) / cols, v: (plan.depth - EDGE * 2) / rows };
      const u = EDGE + col * along.u + (col === 0 || col === cols ? 0 : drift(SEEDS.u));
      const v = EDGE + row * along.v + (row === 0 || row === rows ? 0 : drift(SEEDS.v));
      const tree = share(key, SEEDS.tree) < TREES;
      const name = pick(tree ? theme.trees : theme.curb, key, SEEDS.kind);
      const turn = hasSides(name) && (col === 0 || col === cols);
      things.push({
        key,
        name: turn ? turnName(name) : name,
        u,
        v,
        up: 0,
        tall: tree && edge,
        zone: false,
      });
    }
  }
  return things;
}

/** Tables, bikes and crates against the two walls that the owner sees. */
function wallThings(plan: PlacePlan, blocks: readonly Block[]): readonly Candidate[] {
  const { walls } = themeOf(plan.computerId);
  return blocks.flatMap(({ seat, u, v, half }) => {
    // A round home has no straight wall, so its things stand a little in front of the curve.
    const sides = ["v", "u"] as const;
    return sides.flatMap(side =>
      WALL.along.flatMap((along, index) => {
        const key = `${seat.id}:${side}:${index}`;
        if (share(key, SEEDS.wall) > WALL.filled) return [];
        const name = pick(walls, key, SEEDS.item);
        const out = half + WALL.out;
        const at =
          side === "v" ? { u: u + along * half, v: v + out } : { u: u + out, v: v + along * half };
        const turn = side === "u" && hasSides(name);
        return [
          { key, name: turn ? turnName(name) : name, ...at, up: 0, tall: false, zone: false },
        ];
      })
    );
  });
}

/** True when the thing stands on free ground and covers no character and no name. */
function fits(
  item: Candidate,
  box: Box,
  plan: PlacePlan,
  blocks: readonly Block[],
  lines: readonly Point[],
  placed: readonly Candidate[]
): boolean {
  const { u, v } = item;
  const room = roomOf(item.name);
  if (Math.min(u, v, plan.width - u, plan.depth - v) < 0.16) return false;
  for (const block of blocks) {
    const near = Math.max(Math.abs(u - block.u), Math.abs(v - block.v)) - block.half;
    if (near < Math.min(0.2, room)) return false;
    if (meets(box, block.body)) return false;
    if (isBefore(u, v, block) && meets(box, block.name)) return false;
  }
  if (item.zone) return true;
  if (lines.some(point => holds(box, point))) return false;
  const inZone = zonesOf(plan).some(
    zone =>
      u > zone.u - room &&
      u < zone.u + zone.width + room &&
      v > zone.v - room &&
      v < zone.v + zone.depth + room
  );
  if (inZone) return false;
  return placed.every(other => {
    const gap = room + roomOf(other.name);
    return Math.abs(other.u - u) > gap || Math.abs(other.v - v) > gap;
  });
}

/** The part of a thing behind a building. A thing that nobody sees costs nothing when it is gone. */
function isHidden(item: Candidate, box: Box, blocks: readonly Block[]): boolean {
  const middle = (box.left + box.right) / 2;
  return blocks.some(
    block =>
      !isBefore(item.u, item.v, block) &&
      middle > block.bounds.left + 12 &&
      middle < block.bounds.right - 12 &&
      box.top > block.roof.y - 8 &&
      box.bottom < block.bounds.bottom
  );
}

const cache = new WeakMap<PlacePlan, Scenery>();

export function sceneryOf(plan: PlacePlan): Scenery {
  const known = cache.get(plan);
  if (known) return known;
  const blocks = blocksOf(plan);
  const lines = linePointsOf(blocks);
  const placed: Candidate[] = [];
  const boxOf = ({ name, u, v, up }: Candidate) => boxAt(onStreet(u, v, up), PROP_BOXES[name]);
  for (const item of [...zoneThings(plan), ...wallThings(plan, blocks), ...streetThings(plan)]) {
    const box = boxOf(item);
    if (fits(item, box, plan, blocks, lines, placed) && !isHidden(item, box, blocks))
      placed.push(item);
  }
  const ground: SceneryItem[] = [];
  const bySeat = new Map<string, SceneryItem[]>();
  const done: { box: Box; host: number }[] = [];
  let loops = 0;
  // Back to front. A thing waits for the last building behind it, and for the things behind it.
  for (const item of placed.toSorted((a, b) => a.u + a.v - b.u - b.v)) {
    const box = boxOf(item);
    let host = blocks.findLastIndex(
      block => isBefore(item.u, item.v, block) && meets(box, block.bounds)
    );
    for (const other of done) if (other.host > host && meets(box, other.box)) host = other.host;
    const covers = blocks.some(
      (block, index) =>
        index <= host && !isBefore(item.u, item.v, block) && meets(box, block.bounds)
    );
    if (covers && !item.tall) continue;
    done.push({ box, host });
    const moves = item.motion !== undefined && loops < LOOPS;
    if (moves) loops += 1;
    const drawn: SceneryItem = {
      key: item.key,
      name: item.name,
      at: onStreet(item.u, item.v, item.up),
      tall: item.tall,
      turned: item.turned,
      ...(moves ? { motion: item.motion } : {}),
    };
    const seat = blocks[host]?.seat;
    if (!seat) ground.push(drawn);
    else bySeat.set(seat.id, [...(bySeat.get(seat.id) ?? []), drawn]);
  }
  const scenery = { ground, bySeat };
  cache.set(plan, scenery);
  return scenery;
}
