/**
 * Seats of one place.
 *
 * How seats stay where they are: pass the last plan as `previous`. Each session that has a seat
 * keeps that exact grid point, whatever its state. A group stands on the seat of its first folded
 * member. Only a session without a seat looks for one: in its family, then in free ground, then in
 * a new strip at the growth side of the place. The grid origin is never touched, and the world
 * keeps one strip free beside each place. Thus one start or one end moves nobody.
 *
 * The home of an always-on agent stands at the front of the place and never moves, also when the
 * snapshot changes as a whole. Its children take free seats beside it.
 *
 * Without `previous` the plan is the most compact one for the snapshot.
 */
import type { FleetComputer, FleetSnapshot, PlaceMetrics, PlacePlan, Seat } from "../contract";
import { familyBlock, poolBlock, type Block } from "./block";
import { cellPoint, placeBounds, type Ground, type Region } from "./ground";
import { cellsAt, homeBlock, withHomes } from "./homes";
import { settle } from "./keep";
import { bestSpot, rectsTouch, type Rect } from "./pack";
import { flatten, poolId, type Roster } from "./roster";
import { seatView, Standing, type SeatView } from "./shade";
import { teamRosterOf } from "./teams";

/** A family steps this part of a seat pitch aside when a leader would cover a seat. */
const NUDGE_SHARE = 0.5;
/** Sides to aim for, in parts of the least square that can hold the families. */
const TARGETS = [1, 0, 1.2];
/** A place this near to the least square needs no other try. */
const GOOD = 1.08;
const NO_GROUPS: ReadonlySet<string> = new Set();

function extent(rects: readonly Rect[]): { width: number; height: number } {
  return {
    width: Math.max(0, ...rects.map(rect => rect.x + rect.width)),
    height: Math.max(0, ...rects.map(rect => rect.y + rect.height)),
  };
}

/** Puts the blocks side by side inside a square of this side, and beyond it when they need more. */
function packInto(
  side: number,
  leastWidth: number,
  blocks: readonly Block[],
  metrics: PlaceMetrics,
  view: SeatView
): readonly Rect[] {
  const { seatPitch, familyGap } = metrics;
  const taken: Rect[] = [];
  const seated = new Standing(view);
  for (const block of blocks) {
    const now = extent(taken);
    const size = { width: block.cols * seatPitch.u, height: block.rows * seatPitch.v };
    const spot = bestSpot(
      size,
      taken,
      familyGap,
      rect =>
        taken.every(other => !rectsTouch(rect, other, familyGap)) &&
        cellsAt(block, rect, metrics).every(cell => seated.isClear(cell)),
      rect => {
        const width = Math.max(now.width, rect.x + rect.width, side, leastWidth);
        const height = Math.max(now.height, rect.y + rect.height, side);
        // Both sides count in an isometric width. The rest prefers a square, then the back.
        const square = Math.abs(width - height) / (width + height);
        const back = (rect.x + rect.y) / (width + height);
        return width + height + (square + back) * familyGap;
      },
      Math.min(seatPitch.u, seatPitch.v) * NUDGE_SHARE
    );
    const rect = spot ?? { x: now.width + familyGap, y: 0, ...size };
    taken.push(rect);
    for (const cell of cellsAt(block, rect, metrics)) seated.add(cell);
  }
  return taken;
}

/** Puts the family blocks side by side, the largest at the back. No leader covers a seat. */
function packBlocks(
  leastWidth: number,
  blocks: readonly Block[],
  metrics: PlaceMetrics,
  view: SeatView
): readonly Rect[] {
  const { seatPitch, familyGap } = metrics;
  const area = blocks.reduce(
    (sum, { cols, rows }) =>
      sum + (cols * seatPitch.u + familyGap) * (rows * seatPitch.v + familyGap),
    0
  );
  const least = Math.sqrt(area);
  let best: readonly Rect[] = [];
  let bestSize = Number.POSITIVE_INFINITY;
  for (const target of blocks.length > 2 ? TARGETS : [0]) {
    const rects = packInto(least * target, leastWidth, blocks, metrics, view);
    const { width, height } = extent(rects);
    const size = Math.max(width, leastWidth) + height;
    if (size >= bestSize) continue;
    [best, bestSize] = [rects, size];
    if (bestSize < least * 2 * GOOD) break;
  }
  return best;
}

function freshGround(roster: Roster, computerId: string, metrics: PlaceMetrics): Ground {
  const view = seatView(metrics);
  const families = roster.families
    .map(leader => ({ leader, block: familyBlock(leader, view) }))
    .sort((a, b) => b.block.cols * b.block.rows - a.block.cols * a.block.rows);
  const parts = families.map(({ leader, block }) => ({
    id: `family:${leader.ownerId}`,
    leaderSeatId: leader.id as string | null,
    block,
  }));
  if (roster.pool.length > 0) {
    parts.push({ id: poolId(computerId), leaderSeatId: null, block: poolBlock(roster.pool, view) });
  }
  const back = parts.map(part => part.block);
  const homes = roster.homes.map(home => homeBlock(home, view));
  const rects = withHomes(
    homes,
    leastWidth => {
      const spots = packBlocks(leastWidth, back, metrics, view);
      return {
        rects: spots,
        cells: spots.flatMap((rect, index) => cellsAt(back[index]!, rect, metrics)),
      };
    },
    metrics,
    view
  );
  for (const [index, home] of roster.homes.entries()) {
    parts.push({ id: `family:${home.ownerId}`, leaderSeatId: home.id, block: homes[index]! });
  }
  const { margin, minPlace } = metrics;
  const size = extent(rects);
  const width = Math.max(minPlace.width, size.width + margin * 2);
  const depth = Math.max(minPlace.depth, size.height + margin * 2);
  const shift = { u: (width - size.width) / 2, v: (depth - size.height) / 2 };
  const seats = new Map<string, Seat>();
  const regions = parts.map(({ id, leaderSeatId, block }, index): Region => {
    const rect = rects[index]!;
    const { cols, rows } = block;
    const region = { id, leaderSeatId, u: rect.x + shift.u, v: rect.y + shift.v, cols, rows };
    for (const { need, ...cell } of block.seats) {
      seats.set(need.id, {
        ...(need.home ? { home: true } : {}),
        ...(need.team ? { team: true } : {}),
        id: need.id,
        kind: need.kind,
        at: { ...cellPoint(region, cell, metrics), level: need.level },
        sessionIds: need.sessionIds,
        parentSeatId: need.parentSeatId,
        familyId: id,
      });
    }
    return region;
  });
  return { width, depth, regions, seats };
}

function toPlan(
  computerId: string,
  ground: Ground,
  order: readonly string[],
  origin: PlacePlan["origin"],
  metrics: PlaceMetrics
): PlacePlan {
  const seats = order.map(id => ground.seats.get(id)!);
  const byFamily = new Map<string, string[]>();
  for (const { id, familyId } of seats) {
    const family = byFamily.get(familyId);
    if (family) family.push(id);
    else byFamily.set(familyId, [id]);
  }
  const bounds = placeBounds(ground.width, ground.depth, metrics);
  return {
    computerId,
    width: ground.width,
    depth: ground.depth,
    seats,
    families: ground.regions.map(region => ({
      id: region.id,
      leaderSeatId: region.leaderSeatId,
      seatIds: byFamily.get(region.id) ?? [],
      area: {
        u: region.u,
        v: region.v,
        width: region.cols * metrics.seatPitch.u,
        depth: region.rows * metrics.seatPitch.v,
      },
    })),
    origin,
    bounds: { ...bounds, x: bounds.x + origin.x, y: bounds.y + origin.y },
  };
}

/**
 * Plans one place. Its origin is the one of `previous`, or zero until `planWorld` sets it.
 * Opened groups that do not fit in the free ground make a new plan of this place only.
 */
export function planPlace(
  computer: FleetComputer,
  snapshot: FleetSnapshot,
  metrics: PlaceMetrics,
  expandedGroupIds: ReadonlySet<string> = NO_GROUPS,
  previous: PlacePlan | null = null
): PlacePlan {
  const seated = new Set(
    previous?.seats.flatMap(seat => (seat.kind === "group" ? [] : seat.sessionIds))
  );
  const roster = teamRosterOf(snapshot, computer.id, {
    homeLevel: metrics.homeLevel,
    show: metrics.show ?? "teams",
    expanded: expandedGroupIds,
    seated,
  });
  const needs = flatten([...roster.families, ...roster.pool, ...roster.homes]);
  const ground =
    (previous && settle(needs, previous, metrics, expandedGroupIds.size > 0)) ??
    freshGround(roster, computer.id, metrics);
  return toPlan(
    computer.id,
    ground,
    needs.map(need => need.id),
    previous?.origin ?? { x: 0, y: 0 },
    metrics
  );
}
