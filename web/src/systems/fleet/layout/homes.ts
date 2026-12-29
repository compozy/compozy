/**
 * The homes of always-on agents: a band at the front of the place, in start order. Homes at rest
 * stand side by side. The children of a home stand in front of it or beside it.
 */
import type { PlaceMetrics } from "../contract";
import { familyBlock, raisedOf, type Block, type BlockSeat, type Cell } from "./block";
import type { Rect } from "./pack";
import type { SeatNeed } from "./roster";
import { Standing, type RaisedCell, type SeatView } from "./shade";

/**
 * Where children stand, counted from their home: in front of it, then beside it. A child skips a
 * cell where the home would hide it, which depends on the height that the style gives a home.
 */
const AROUND: readonly Cell[] = [
  { col: 0, row: 1 },
  { col: 1, row: 1 },
  { col: 1, row: 0 },
  { col: -1, row: 1 },
  { col: -1, row: 0 },
];
/** The next row of homes stands behind the ground of these rows, so each home can take children. */
const WITH_CHILDREN = 2;
/** Rows of homes to try. */
const SHELVES = [1, 2, 3];
/** What one more row of homes costs, in seat steps. One row reads best. */
const SHELF_COST = 1;
/** A block steps this part of a seat aside until it covers nobody. */
const STEP = 0.25;
/** The most steps before a tight spot is good enough. */
const MOST_STEPS = 16;

/** The home at the back, its children around it. A large or deep family takes the usual shape. */
export function homeBlock(home: SeatNeed, view: SeatView): Block {
  if (home.children.some(child => child.children.length > 0)) return familyBlock(home, view);
  const standing = new Standing(view);
  const seats: BlockSeat[] = [{ need: home, col: 0, row: 0 }];
  standing.add(raisedOf(home, { col: 0, row: 0 }));
  const free = new Set(AROUND);
  for (const need of home.children) {
    const cell = [...free].find(at => standing.isClear(raisedOf(need, at)));
    if (!cell) return familyBlock(home, view);
    free.delete(cell);
    standing.add(raisedOf(need, cell));
    seats.push({ need, ...cell });
  }
  const left = Math.min(...seats.map(seat => seat.col));
  return {
    cols: Math.max(...seats.map(seat => seat.col)) - left + 1,
    rows: Math.max(...seats.map(seat => seat.row)) + 1,
    seats: seats.map(seat => ({ ...seat, col: seat.col - left })),
  };
}

/** The seats of a block when its corner stands at `rect`, in cells of the whole place. */
export function cellsAt(
  block: Block,
  rect: Pick<Rect, "x" | "y">,
  metrics: PlaceMetrics
): readonly RaisedCell[] {
  const col = rect.x / metrics.seatPitch.u;
  const row = rect.y / metrics.seatPitch.v;
  return block.seats.map(seat => raisedOf(seat.need, { col: col + seat.col, row: row + seat.row }));
}

type Shelf = readonly Block[];

const isNarrow = (block: Block) => block.cols === 1;

/** Free ground between two neighbors of one row. Narrow ones stand side by side. */
const gapOf = (a: Block, b: Block, metrics: PlaceMetrics) =>
  isNarrow(a) && isNarrow(b) ? 0 : metrics.familyGap;

function widthOf(shelf: Shelf, metrics: PlaceMetrics): number {
  return shelf.reduce((sum, block, index) => {
    const before = shelf[index - 1];
    return sum + block.cols * metrics.seatPitch.u + (before ? gapOf(before, block, metrics) : 0);
  }, 0);
}

/** Splits the blocks into rows of about the same width, in their order. */
function shelvesOf(blocks: readonly Block[], count: number, metrics: PlaceMetrics): Shelf[] {
  const target = widthOf(blocks, metrics) / count;
  const shelves: Block[][] = [[]];
  for (const block of blocks) {
    const shelf = shelves.at(-1)!;
    const half = (block.cols * metrics.seatPitch.u) / 2;
    if (shelf.length > 0 && shelves.length < count && widthOf(shelf, metrics) + half > target) {
      shelves.push([block]);
    } else shelf.push(block);
  }
  return shelves;
}

/** Puts one row in order. A block that would cover its neighbor steps aside. */
function placeShelf(
  shelf: Shelf,
  metrics: PlaceMetrics,
  view: SeatView
): { starts: readonly number[]; width: number } {
  const standing = new Standing(view);
  const starts: number[] = [];
  let edge = 0;
  for (const [index, block] of shelf.entries()) {
    const before = shelf[index - 1];
    let x = edge + (before ? gapOf(before, block, metrics) : 0);
    for (let step = 0; step < MOST_STEPS; step += 1) {
      if (cellsAt(block, { x, y: 0 }, metrics).every(cell => standing.isClear(cell))) break;
      x += metrics.seatPitch.u * STEP;
    }
    starts.push(x);
    edge = x + block.cols * metrics.seatPitch.u;
    for (const cell of cellsAt(block, { x, y: 0 }, metrics)) standing.add(cell);
  }
  return { starts, width: edge };
}

/** Puts the rows in front of the seats that stand already. */
function placeShelves(
  shelves: readonly Shelf[],
  behind: Back & { width: number; height: number },
  metrics: PlaceMetrics,
  view: SeatView
): readonly Rect[] {
  const { seatPitch, familyGap } = metrics;
  const standing = new Standing(view);
  for (const cell of behind.cells) standing.add(cell);
  const lines = shelves.map(shelf => ({ shelf, ...placeShelf(shelf, metrics, view) }));
  const width = Math.max(behind.width, ...lines.map(line => line.width));
  const rects: Rect[] = [];
  let front = behind.cells.length > 0 ? behind.height + familyGap : 0;
  for (const line of lines) {
    const left = (width - line.width) / 2;
    const cells = (y: number) =>
      line.shelf.flatMap((block, index) =>
        cellsAt(block, { x: left + line.starts[index]!, y }, metrics)
      );
    let y = front;
    for (let step = 0; step < MOST_STEPS; step += 1) {
      if (cells(y).every(cell => standing.isClear(cell))) break;
      y += seatPitch.v * STEP;
    }
    for (const cell of cells(y)) standing.add(cell);
    for (const [index, block] of line.shelf.entries()) {
      rects.push({
        x: left + line.starts[index]!,
        y,
        width: block.cols * seatPitch.u,
        height: block.rows * seatPitch.v,
      });
    }
    const rows = Math.max(WITH_CHILDREN, ...line.shelf.map(block => block.rows));
    front = y + rows * seatPitch.v + familyGap;
  }
  return rects;
}

interface Back {
  rects: readonly Rect[];
  cells: readonly RaisedCell[];
}

/**
 * Finds the best number of rows. `packBack` packs the families behind the band, at least as wide
 * as the band when that costs no more ground.
 */
export function withHomes(
  homes: readonly Block[],
  packBack: (leastWidth: number) => Back,
  metrics: PlaceMetrics,
  view: SeatView
): readonly Rect[] {
  if (homes.length === 0) return packBack(0).rects;
  let best: readonly Rect[] = [];
  let bestCost = Number.POSITIVE_INFINITY;
  for (const count of SHELVES) {
    if (count > homes.length) break;
    const shelves = shelvesOf(homes, count, metrics);
    const back = packBack(Math.max(...shelves.map(shelf => widthOf(shelf, metrics))));
    const width = Math.max(0, ...back.rects.map(rect => rect.x + rect.width));
    const height = Math.max(0, ...back.rects.map(rect => rect.y + rect.height));
    const band = placeShelves(shelves, { ...back, width, height }, metrics, view);
    const right = Math.max(width, ...band.map(rect => rect.x + rect.width));
    const front = Math.max(...band.map(rect => rect.y + rect.height));
    const cost = right + front + (count - 1) * SHELF_COST * metrics.seatPitch.v;
    if (cost < bestCost) [best, bestCost] = [[...back.rects, ...band], cost];
  }
  return best;
}
