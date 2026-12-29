/**
 * The shape of one family on a lattice. A cell is one seat pitch. The leader has the back corner,
 * so an isometric projection shows it above and centered on its children: cells with the same
 * `col + row` form one row on the screen, and each next row stands in front.
 */
import type { SeatNeed } from "./roster";
import { clash, Standing, type RaisedCell, type SeatView } from "./shade";

export interface Cell {
  col: number;
  row: number;
}

export interface BlockSeat extends Cell {
  need: SeatNeed;
}

export interface Block {
  cols: number;
  rows: number;
  seats: readonly BlockSeat[];
}

const LEADER_CELL: Cell = { col: 0, row: 0 };

/** Rows on the screen from back to front, and each row from left to right. */
function byScreenRow(a: Cell, b: Cell): number {
  return a.col + a.row - (b.col + b.row) || a.col - b.col;
}

/** The arc of cells at one distance from the leader, from left to right. */
function ring(distance: number): readonly Cell[] {
  const left = Array.from({ length: distance }, (_, col) => ({ col, row: distance }));
  const right = Array.from({ length: distance }, (_, step) => ({
    col: distance,
    row: distance - 1 - step,
  }));
  return [...left, { col: distance, row: distance }, ...right];
}

/** Takes `count` cells of an arc around its center, the middle one only for an odd count. */
function balanced(arc: readonly Cell[], count: number): readonly Cell[] {
  const center = (arc.length - 1) / 2;
  const skip = arc.length % 2 === 1 && count % 2 === 0 ? center : -1;
  const offset = (index: number) => Math.abs(index - center);
  const near = arc
    .flatMap((_, index) => (index === skip ? [] : [index]))
    .sort((a, b) => offset(a) - offset(b) || a - b);
  const taken = new Set(near.slice(0, count));
  return arc.filter((_, index) => taken.has(index));
}

/** The seat of a need on this cell, for the check of what hides what. */
export function raisedOf(need: SeatNeed, { col, row }: Cell): RaisedCell {
  return { col, row, level: need.level, twoLines: need.twoLines, home: need.home };
}

/**
 * Cells for a family where no child leads. The outer arc fills first: its lines cross nothing.
 * Two children stand at the sides and one child stands in front. A low leader hides the cells
 * beside it, so its children stand one step further.
 */
function fanCells(leader: SeatNeed, count: number, view: SeatView) {
  const raised = raisedOf(leader, LEADER_CELL);
  const isClear = (cell: Cell) => !clash({ ...cell, level: 0 }, raised, view);
  const arcs: (readonly Cell[])[] = [];
  let side = 1;
  for (let room = 0; room < count || side < 2; side += 1) {
    const arc = ring(side).filter(isClear);
    arcs.push(arc);
    room += arc.length;
  }
  const cells: Cell[] = [];
  let left = count;
  for (const arc of arcs.reverse()) {
    if (left === 0) break;
    const taken = left >= arc.length ? arc : balanced(arc, left);
    cells.push(...taken);
    left -= taken.length;
  }
  return { side, cells: cells.sort(byScreenRow) };
}

class Lattice {
  private readonly taken = new Set<number>();

  constructor(
    readonly cols: number,
    readonly rows: number
  ) {}

  fits(at: Cell, cols: number, rows: number): boolean {
    if (at.col + cols > this.cols || at.row + rows > this.rows) return false;
    for (let col = at.col; col < at.col + cols; col += 1) {
      for (let row = at.row; row < at.row + rows; row += 1) {
        if (this.taken.has(col * this.rows + row)) return false;
      }
    }
    return true;
  }

  take(at: Cell, cols: number, rows: number): void {
    for (let col = at.col; col < at.col + cols; col += 1) {
      for (let row = at.row; row < at.row + rows; row += 1) this.taken.add(col * this.rows + row);
    }
  }

  cells(): readonly Cell[] {
    return Array.from({ length: this.cols * this.rows }, (_, index) => ({
      col: Math.floor(index / this.rows),
      row: index % this.rows,
    }));
  }
}

/** How near the straight way from the leader's cell to `to` passes `cell`. Cells. */
function isOnWay(cell: Cell, to: Cell): boolean {
  const length = to.col * to.col + to.row * to.row;
  const along = (cell.col * to.col + cell.row * to.row) / length;
  if (along <= 0 || along >= 1) return false;
  return Math.hypot(cell.col - to.col * along, cell.row - to.row * along) < WAY_WIDTH;
}

/** Half the free way that a line needs, in cells. */
const WAY_WIDTH = 0.5;
/** Cells of extra size that one crossed seat is worth. */
const CROSSING_COST = 1.5;
/** Larger blocks to try after the first one that fits. */
const EXTRA_SIZES = 3;

interface Draft {
  block: Block;
  crossings: number;
}

/**
 * Puts the blocks of children that lead at the sides, and an odd one in front. Each other child
 * then takes the cell with the clearest way to the leader.
 */
function mixedBlock(
  leader: SeatNeed,
  blocks: readonly Block[],
  leaves: readonly SeatNeed[],
  cols: number,
  rows: number,
  view: SeatView
): Draft | null {
  const lattice = new Lattice(cols, rows);
  const seats: BlockSeat[] = [];
  /** The ends of the lines that start at this leader. */
  const ends: Cell[] = [];
  let crossings = 0;
  const crossed = (to: Cell) => seats.filter(seat => isOnWay(seat, to)).length;
  const standing = new Standing(view);
  const stand = (need: SeatNeed, { col, row }: Cell) => {
    seats.push({ need, col, row });
    standing.add(raisedOf(need, { col, row }));
  };
  const isClear = (cell: Cell, need: SeatNeed) => standing.isClear(raisedOf(need, cell));
  stand(leader, LEADER_CELL);
  lattice.take(LEADER_CELL, 1, 1);
  const inFront = blocks.length % 2 === 1 ? blocks[0] : undefined;
  for (const [index, block] of blocks.entries()) {
    const lean = (at: Cell) => at.col + block.cols / 2 - (at.row + block.rows / 2);
    const cost = (at: Cell) => {
      const back = (at.col + at.row) / (cols + rows);
      if (block === inFront) return Math.abs(lean(at)) - back;
      const side = index % 2 === 0 ? lean(at) : -lean(at);
      return side + crossed(at) * CROSSING_COST + back;
    };
    let best: Cell | null = null;
    for (const at of lattice.cells()) {
      if (!lattice.fits(at, block.cols, block.rows)) continue;
      const clear = block.seats.every(seat =>
        isClear({ col: at.col + seat.col, row: at.row + seat.row }, seat.need)
      );
      if (!clear) continue;
      if (!best || cost(at) < cost(best)) best = at;
    }
    if (!best) return null;
    crossings += crossed(best);
    lattice.take(best, block.cols, block.rows);
    ends.push(best);
    for (const seat of block.seats) {
      stand(seat.need, { col: best.col + seat.col, row: best.row + seat.row });
    }
  }
  const free = new Set(lattice.cells().filter(at => lattice.fits(at, 1, 1)));
  if (free.size < leaves.length) return null;
  const cells: Cell[] = [];
  for (let count = 0; count < leaves.length; count += 1) {
    let best: Cell | null = null;
    let bestCost = Number.POSITIVE_INFINITY;
    for (const at of free) {
      if (!isClear(at, leaves[count]!)) continue;
      const lines = crossed(at) + ends.filter(end => isOnWay(at, end)).length;
      const cost = lines + (at.col + at.row) / (cols + rows);
      if (cost < bestCost) [best, bestCost] = [at, cost];
    }
    if (!best) return null;
    crossings += Math.floor(bestCost);
    free.delete(best);
    ends.push(best);
    cells.push(best);
    stand(leaves[count]!, best);
  }
  // The leaves then read from back to front and from left to right, in start order.
  const ordered = cells.sort(byScreenRow);
  const alone = new Set(leaves);
  const inner = seats.filter(seat => !alone.has(seat.need));
  const placed = leaves.map((need, index) => ({ need, ...ordered[index]! }));
  return { block: { cols, rows, seats: [...inner, ...placed] }, crossings };
}

/** One family, with the families of the children that lead as smaller blocks inside it. */
export function familyBlock(leader: SeatNeed, view: SeatView): Block {
  const leaves = leader.children.filter(child => child.children.length === 0);
  const inner = leader.children
    .flatMap(child => (child.children.length > 0 ? [familyBlock(child, view)] : []))
    .sort((a, b) => b.cols * b.rows - a.cols * a.rows);
  if (inner.length === 0) {
    const { side, cells } = fanCells(leader, leaves.length, view);
    return {
      cols: side,
      rows: side,
      seats: [
        { need: leader, ...LEADER_CELL },
        ...leaves.map((need, index) => ({ need, ...cells[index]! })),
      ],
    };
  }
  const filled = inner.reduce((sum, block) => sum + block.cols * block.rows, leaves.length + 1);
  let cols = Math.ceil(Math.sqrt(filled));
  let rows = Math.ceil(filled / cols);
  let best: Draft | null = null;
  const cost = ({ block, crossings }: Draft) => block.cols + block.rows + crossings * CROSSING_COST;
  for (let extra = 0; extra < EXTRA_SIZES;) {
    const draft = mixedBlock(leader, inner, leaves, cols, rows, view);
    if (draft && (!best || cost(draft) < cost(best))) best = draft;
    if (best) extra += 1;
    if (cols > rows) rows += 1;
    else cols += 1;
  }
  return best!.block;
}

/** Puts each session on the first cell where its name and the names around it cover no face. */
function poolSeats(needs: readonly SeatNeed[], cells: Cell[], view: SeatView): BlockSeat[] | null {
  const free = new Set(cells);
  const standing = new Standing(view);
  const seats: BlockSeat[] = [];
  for (const need of needs) {
    const cell = [...free].find(at => standing.isClear(raisedOf(need, at)));
    if (!cell) return null;
    free.delete(cell);
    standing.add(raisedOf(need, cell));
    seats.push({ need, ...cell });
  }
  return seats;
}

/** Sessions without a leader: one compact block, filled from the back. */
export function poolBlock(needs: readonly SeatNeed[], view: SeatView): Block {
  let cols = Math.ceil(Math.sqrt(needs.length));
  let rows = Math.ceil(needs.length / cols);
  for (;;) {
    const seats = poolSeats(needs, [...new Lattice(cols, rows).cells()].sort(byScreenRow), view);
    if (seats) return { cols, rows, seats };
    if (cols > rows) rows += 1;
    else cols += 1;
  }
}
