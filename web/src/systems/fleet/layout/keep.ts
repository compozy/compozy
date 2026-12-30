/** The next plan of a place: seats that exist keep their point, new sessions take free ones. */
import type { PlaceMetrics, PlacePlan, Seat } from "../contract";
import type { Cell } from "./block";
import {
  cellOf,
  cellPoint,
  growthSide,
  growthStep,
  regionRect,
  regionsOf,
  type Ground,
  type Region,
} from "./ground";
import { bestSpot, rectsTouch, type Rect } from "./pack";
import { poolId, UNDER_PARENT, type SeatNeed } from "./roster";
import { clash, covers, seatView, type RaisedCell, type SeatView } from "./shade";

/** Above this share of new work the snapshot is another one, and a compact plan reads better. */
const NEW_SHARE = 0.5;
/** A small place accepts this many new sessions without a new plan. */
const NEW_ALWAYS = 3;

/** Ground that shares an edge, or keeps the exact gap, does not touch. */
const TOUCH = 1e-6;
/** Heights that a seat tries when its session becomes a leader between other seats. */
const RISES = [1, 0.75, 0.5, 0.25];

interface Spot {
  region: Region;
  cell: Cell;
}

class Keeper {
  readonly regions: Region[];
  /** The regions of the last plan. A home can rename a new region, but never one of these. */
  private readonly oldRegions: ReadonlyMap<string, Region>;
  readonly seats = new Map<string, Seat>();
  width: number;
  depth: number;
  private readonly taken = new Set<string>();
  private readonly view: SeatView;
  /** The seats whose names have two lines, and whether the new seat is one of them. */
  private readonly tall: ReadonlySet<string>;
  private seeksTall = false;
  /** Keeps the faces free of the second line of a home. The owner sees that line only near. */
  private keepsLines = true;
  /** The regions of homes. They stand side by side, without the gap between families. */
  private readonly homes: Set<string>;

  constructor(
    private readonly previous: PlacePlan,
    regions: Region[],
    private readonly metrics: PlaceMetrics,
    twoLines: ReadonlySet<string>
  ) {
    this.tall = twoLines;
    this.homes = new Set(previous.seats.flatMap(seat => (seat.home ? [seat.familyId] : [])));
    this.regions = regions;
    this.oldRegions = new Map(regions.map(region => [region.id, region]));
    this.width = previous.width;
    this.depth = previous.depth;
    this.view = seatView(metrics);
  }

  keep(need: SeatNeed, old: Seat): void {
    const region = this.oldRegions.get(old.familyId)!;
    const spot = { region, cell: cellOf(region, old, this.metrics) };
    // The exact old point, so a rounding step cannot move a seat.
    this.put(need, spot, { ...old.at, level: this.levelOf(need, old) });
  }

  sit(need: SeatNeed, spot: Spot): void {
    const at = { ...cellPoint(spot.region, spot.cell, this.metrics), level: 0 };
    const level = need.home
      ? need.level
      : this.riseAt(at, this.topOf(need), [...this.seats.values()]);
    this.put(need, spot, { ...at, level });
  }

  private put(need: SeatNeed, { region, cell }: Spot, at: Seat["at"]): void {
    this.taken.add(this.key(region, cell));
    this.seats.set(need.id, {
      ...(need.home ? { home: true } : {}),
      ...(need.team ? { team: true } : {}),
      id: need.id,
      kind: need.kind,
      at,
      sessionIds: need.sessionIds,
      parentSeatId: need.parentSeatId,
      familyId: region.id,
    });
  }

  /** The most that a seat can rise and stay under its own leader. */
  private topOf(need: SeatNeed): number {
    const parent = need.parentSeatId === null ? undefined : this.seats.get(need.parentSeatId);
    return parent ? Math.min(need.level, parent.at.level * UNDER_PARENT) : need.level;
  }

  /** A leader keeps its height. A new leader rises as far as it covers nobody behind it. */
  private levelOf(need: SeatNeed, old: Seat): number {
    if (need.kind !== "leader" || need.home) return need.level;
    const parent = need.parentSeatId === null ? undefined : this.seats.get(need.parentSeatId);
    const isBelow = !parent || old.at.level < parent.at.level;
    if (old.kind === "leader" && isBelow) return old.at.level;
    const top = this.topOf(need);
    return this.riseAt(
      old.at,
      top,
      this.previous.seats.filter(seat => seat !== old)
    );
  }

  /** The highest part of `top` that covers no other seat. */
  private riseAt(at: Seat["at"], top: number, others: readonly Seat[]): number {
    if (top === 0) return 0;
    const cells = others.map(seat => this.raisedSeat(seat));
    const rise = RISES.find(part => {
      const raised = this.raised({ ...at, level: top * part });
      return cells.every(cell => !covers(raised, cell, this.view));
    });
    return top * (rise ?? RISES.at(-1)!);
  }

  private raised({ u, v, level }: Seat["at"], twoLines = false): RaisedCell {
    const { seatPitch } = this.metrics;
    return { col: u / seatPitch.u, row: v / seatPitch.v, level, twoLines };
  }

  private raisedSeat({ id, at, home }: Seat): RaisedCell {
    return { ...this.raised(at, this.tall.has(id)), home: home && this.keepsLines };
  }

  /** True when a new seat at this point covers nobody and nobody covers it. */
  private isClear(at: Seat["at"], isHome = false): boolean {
    const cell = { ...this.raised(at, this.seeksTall), home: isHome };
    for (const seat of this.seats.values()) {
      if (clash(cell, this.raisedSeat(seat), this.view)) return false;
    }
    return true;
  }

  /** A free cell for a new seat, near its leader. `grow` allows other ground and new ground. */
  find(need: SeatNeed, grow: boolean): Spot | null {
    this.seeksTall = need.twoLines;
    const parent = need.parentSeatId === null ? null : (this.seats.get(need.parentSeatId) ?? null);
    const home = this.regions.filter(region =>
      parent ? region.id === parent.familyId : region.leaderSeatId === null
    );
    const inHome = this.withFamily(home, parent, false);
    if (inHome || !grow) return inHome;
    // The front of the place is free ground, so the children of a home stay with it.
    const inFront = parent?.home ? this.withFamily(home, parent, true) : null;
    if (inFront) return inFront;
    return (
      this.freeSeat(parent) ??
      // The place kept no ground beside it, so a tight seat is better than a push on a neighbor.
      (hasFreeSeat(this.previous, this.metrics, this.tall) ? this.freeSeat(parent, false) : null) ??
      this.extend(home, parent, true) ??
      this.newStrip(parent)
    );
  }

  /**
   * A cell on the ground of the family. In a row of low homes the second line of the neighbor can
   * reach the child in front. A child near its home is better than a clear line.
   */
  private withFamily(regions: readonly Region[], parent: Seat | null, grow: boolean): Spot | null {
    const near = () => this.freeCell(regions, parent) ?? this.extend(regions, parent, grow);
    const spot = near();
    if (spot || !parent?.home) return spot;
    this.keepsLines = false;
    const tight = near();
    this.keepsLines = true;
    return tight;
  }

  /** A cell that a new session can take anywhere in the place, whoever leads it. */
  freeSeat(parent: Seat | null, clear = true): Spot | null {
    const pools = this.regions.filter(region => region.leaderSeatId === null);
    const free = this.freeCell(pools, parent, clear);
    if (free) return free;
    const region = this.newRegion(parent, clear);
    return region && this.freeCell([region], parent, false);
  }

  /** Takes this many free seats, one after the other. */
  hasRoomFor(count: number): boolean {
    for (let taken = 0; taken < count; taken += 1) {
      const spot = this.freeSeat(null);
      if (!spot) return false;
      this.taken.add(this.key(spot.region, spot.cell));
    }
    return true;
  }

  /** True when each home can take one more child and the place keeps its size. */
  hasRoomAtHomes(): boolean {
    return this.regions.every(region => {
      if (!this.homes.has(region.id)) return true;
      const { cols, rows } = region;
      const home = this.seats.get(region.leaderSeatId ?? "") ?? null;
      const spot = this.withFamily([region], home, false);
      [region.cols, region.rows] = [cols, rows];
      return spot !== null;
    });
  }

  /** Puts the seats of the last plan on their points, to look for free ones. */
  fill(): this {
    for (const seat of this.previous.seats) {
      const region = this.oldRegions.get(seat.familyId)!;
      this.taken.add(this.key(region, cellOf(region, seat, this.metrics)));
      this.seats.set(seat.id, seat);
    }
    return this;
  }

  private key(region: Region, cell: Cell): string {
    return `${region.id}/${cell.col}/${cell.row}`;
  }

  private freeCell(regions: readonly Region[], parent: Seat | null, clear = true): Spot | null {
    let best: Spot | null = null;
    let bestScore = Number.POSITIVE_INFINITY;
    for (const region of regions) {
      for (let col = 0; col < region.cols; col += 1) {
        for (let row = 0; row < region.rows; row += 1) {
          if (this.taken.has(this.key(region, { col, row }))) continue;
          const score = this.distance(region, { col, row }, parent);
          if (score >= bestScore) continue;
          const at = { ...cellPoint(region, { col, row }, this.metrics), level: 0 };
          if (clear && !this.isClear(at)) continue;
          [best, bestScore] = [{ region, cell: { col, row } }, score];
        }
      }
    }
    return best;
  }

  /** Cells from the leader, with a cell behind the leader counted as far. */
  private distance(region: Region, cell: Cell, parent: Seat | null): number {
    if (!parent) return cell.col + cell.row;
    const { seatPitch } = this.metrics;
    const at = cellPoint(region, cell, this.metrics);
    const cols = (at.u - parent.at.u) / seatPitch.u;
    const rows = (at.v - parent.at.v) / seatPitch.v;
    const behind = Math.max(0, -(cols + rows));
    return Math.hypot(cols, rows) + behind * 2;
  }

  /** Adds one line of cells in front of a region when no other region stands there. */
  private extend(regions: readonly Region[], parent: Seat | null, grow: boolean): Spot | null {
    const side = growthSide(this.previous);
    const { margin, familyGap } = this.metrics;
    for (const region of regions) {
      const wider = { ...region, cols: region.cols + 1 };
      const deeper = { ...region, rows: region.rows + 1 };
      // The row in front of a home comes before the seats beside it.
      const isWide = region.cols > region.rows || (this.homes.has(region.id) && region.rows === 1);
      for (const next of isWide ? [deeper, wider] : [wider, deeper]) {
        const rect = regionRect(next, this.metrics);
        const others = this.regions.filter(other => other !== region);
        const blocked = others.some(other => {
          const gap = this.homes.has(region.id) && this.homes.has(other.id) ? 0 : familyGap;
          return rectsTouch(rect, regionRect(other, this.metrics), gap - TOUCH);
        });
        const right = rect.x + rect.width + margin;
        const front = rect.y + rect.height + margin;
        const beyondWidth = right > this.width + TOUCH && !(grow && side === "u");
        const beyondDepth = front > this.depth + TOUCH && !(grow && side === "v");
        if (blocked || beyondWidth || beyondDepth) continue;
        const { cols, rows } = region;
        [region.cols, region.rows] = [next.cols, next.rows];
        const spot = this.freeCell([region], parent);
        if (!spot) {
          [region.cols, region.rows] = [cols, rows];
          continue;
        }
        this.width = Math.max(this.width, right);
        this.depth = Math.max(this.depth, front);
        return spot;
      }
    }
    return null;
  }

  /** Ground for a new home, beside the last one. It has its height from the start. */
  findHome(need: SeatNeed): Spot {
    const last = [...this.seats.values()].filter(seat => seat.home).at(-1) ?? null;
    this.seeksTall = need.twoLines;
    const id = `family:${need.ownerId}`;
    const region = this.newRegion(last, true, need) ?? this.newStrip(last).region;
    [region.id, region.leaderSeatId] = [id, need.id];
    this.homes.add(id);
    return { region, cell: { col: 0, row: 0 } };
  }

  /** One new cell in free ground. */
  private newRegion(parent: Seat | null, clear: boolean, home?: SeatNeed): Region | null {
    const { seatPitch, familyGap, margin } = this.metrics;
    const inner = {
      width: this.width - margin * 2,
      height: this.depth - margin * 2,
    };
    const rects = this.regions.map(region => {
      const rect = regionRect(region, this.metrics);
      return { ...rect, x: rect.x - margin, y: rect.y - margin };
    });
    const size = { width: seatPitch.u, height: seatPitch.v };
    const inside = (rect: Rect) =>
      rect.x + rect.width <= inner.width && rect.y + rect.height <= inner.height;
    const free = (rect: Rect) =>
      rects.every(other => !rectsTouch(rect, other, familyGap)) &&
      (!clear ||
        this.isClear(
          {
            u: rect.x + margin + seatPitch.u / 2,
            v: rect.y + margin + seatPitch.v / 2,
            level: home?.level ?? 0,
          },
          home !== undefined
        ));
    const near = (rect: Rect) =>
      parent
        ? Math.hypot(rect.x + margin - parent.at.u, rect.y + margin - parent.at.v)
        : rect.x + rect.y;
    const spot = bestSpot(size, rects, familyGap, rect => inside(rect) && free(rect), near);
    return spot && this.addRegion(spot.x + margin, spot.y + margin);
  }

  /** One new cell in a new strip at the growth side. */
  private newStrip(parent: Seat | null): Spot {
    const { seatPitch, familyGap, margin } = this.metrics;
    const side = growthSide(this.previous);
    const edge = side === "u" ? this.width - margin : this.depth - margin;
    const across = parent ? (side === "u" ? parent.at.v : parent.at.u) : margin;
    const room = (side === "u" ? this.depth : this.width) - margin;
    const cross = side === "u" ? seatPitch.v : seatPitch.u;
    const at = (start: number) => ({
      u: side === "u" ? edge + familyGap + seatPitch.u / 2 : start + cross / 2,
      v: side === "u" ? start + cross / 2 : edge + familyGap + seatPitch.v / 2,
      level: 0,
    });
    const wanted = Math.max(margin, Math.min(across - cross / 2, room - cross));
    // Along the strip, from the leader outward, to the first point that nobody covers.
    const starts = [wanted];
    for (let step = cross / 2; step <= room; step += cross / 2) {
      starts.push(wanted + step, wanted - step);
    }
    const start =
      starts.find(value => value >= margin && value + cross <= room && this.isClear(at(value))) ??
      wanted;
    if (side === "u") this.width += growthStep(side, this.metrics);
    else this.depth += growthStep(side, this.metrics);
    const region =
      side === "u"
        ? this.addRegion(edge + familyGap, start)
        : this.addRegion(start, edge + familyGap);
    return { region, cell: { col: 0, row: 0 } };
  }

  private addRegion(u: number, v: number): Region {
    const base = poolId(this.previous.computerId);
    const used = new Set(this.regions.map(region => region.id));
    let id = base;
    for (let index = 2; used.has(id); index += 1) id = `${base}:${index}`;
    const region: Region = { id, leaderSeatId: null, u, v, cols: 1, rows: 1 };
    this.regions.push(region);
    return region;
  }
}

/** A finished pair stands on one seat. When one of the two leads a new session, both need one. */
const PAIR = 2;

/** True when one more session finds a seat, also below a home, and the place keeps its size. */
export function hasFreeSeat(
  plan: PlacePlan,
  metrics: PlaceMetrics,
  twoLines: ReadonlySet<string>
): boolean {
  const regions = regionsOf(plan, metrics);
  if (!regions) return false;
  const pair = plan.seats.some(seat => seat.kind === "group" && seat.sessionIds.length === PAIR);
  const keeper = new Keeper(plan, regions, metrics, twoLines).fill();
  return keeper.hasRoomAtHomes() && keeper.hasRoomFor(pair ? 2 : 1);
}

/** Old seats that a new seat can inherit: a group from its members, and a member from its group. */
function inherited(
  need: SeatNeed,
  bySession: ReadonlyMap<string, Seat>,
  free: ReadonlySet<Seat>
): Seat | null {
  for (const id of need.sessionIds) {
    const seat = bySession.get(id);
    if (seat && free.has(seat)) return seat;
  }
  return null;
}

/**
 * Seats for `needs` on the ground of `previous`. Returns null when a compact plan is better:
 * the snapshot changed as a whole, or `inPlace` seats of an opened group do not fit.
 */
export function settle(
  needs: readonly SeatNeed[],
  previous: PlacePlan,
  metrics: PlaceMetrics,
  inPlace: boolean
): Ground | null {
  const regions = regionsOf(previous, metrics);
  if (!regions) return null;
  const old = new Map(previous.seats.map(seat => [seat.id, seat]));
  const bySession = new Map(
    previous.seats.flatMap(seat => seat.sessionIds.map(id => [id, seat] as const))
  );
  const twoLines = new Set(needs.flatMap(need => (need.twoLines ? [need.id] : [])));
  const keeper = new Keeper(previous, regions, metrics, twoLines);
  const free = new Set(previous.seats);
  const open: SeatNeed[] = [];
  for (const need of needs) {
    const seat = old.get(need.id);
    if (!seat) {
      open.push(need);
      continue;
    }
    free.delete(seat);
    keeper.keep(need, seat);
  }
  const homeless: SeatNeed[] = [];
  for (const need of open) {
    const seat = inherited(need, bySession, free);
    if (!seat) {
      homeless.push(need);
      continue;
    }
    free.delete(seat);
    keeper.keep(need, seat);
  }
  // A home that has its seat holds this ground: the place grows, and no compact plan replaces it.
  const holds = needs.some(need => need.home && old.has(need.id));
  // A crowd that lost its leader needs many seats, but its sessions were on this map before.
  const isNew = ({ sessionIds }: SeatNeed) => !sessionIds.some(id => bySession.has(id));
  const isOther = homeless.filter(isNew).length > Math.max(NEW_ALWAYS, needs.length * NEW_SHARE);
  if (!inPlace && !holds && isOther) return null;
  for (const need of homeless) {
    const spot = need.home ? keeper.findHome(need) : keeper.find(need, holds || !inPlace);
    if (!spot) return null;
    keeper.sit(need, spot);
  }
  const lived = new Set([...keeper.seats.values()].map(seat => seat.familyId));
  return {
    width: keeper.width,
    depth: keeper.depth,
    regions: keeper.regions.filter(region => lived.has(region.id)),
    seats: keeper.seats,
  };
}
