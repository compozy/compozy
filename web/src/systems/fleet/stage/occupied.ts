/** Cells of the screen that hold rectangles, so a check reads only its neighbors. */
import type { Rect } from "./camera";
import { overlaps } from "./geometry";

const CELL = 128;
/** More rows than any map has at its largest zoom. */
const ROWS = 65_536;

const cellOf = (value: number) => Math.floor(value / CELL);
const keyOf = (column: number, row: number) => column * ROWS + row;

export class Occupied {
  private cells = new Map<number, Rect[]>();

  add(rect: Rect): void {
    for (let x = cellOf(rect.x); x <= cellOf(rect.x + rect.width); x++) {
      for (let y = cellOf(rect.y); y <= cellOf(rect.y + rect.height); y++) {
        const key = keyOf(x, y);
        const list = this.cells.get(key);
        if (list) list.push(rect);
        else this.cells.set(key, [rect]);
      }
    }
  }

  /** Visits each rectangle that touches `rect` one time: in the cell where the two first meet. */
  private each(rect: Rect, visit: (other: Rect) => void): void {
    for (let x = cellOf(rect.x); x <= cellOf(rect.x + rect.width); x++) {
      for (let y = cellOf(rect.y); y <= cellOf(rect.y + rect.height); y++) {
        for (const other of this.cells.get(keyOf(x, y)) ?? []) {
          if (!overlaps(rect, other)) continue;
          const first =
            cellOf(Math.max(rect.x, other.x)) === x && cellOf(Math.max(rect.y, other.y)) === y;
          if (first) visit(other);
        }
      }
    }
  }

  addAll(rects: readonly Rect[]): void {
    for (const rect of rects) this.add(rect);
  }

  hits(rect: Rect): number {
    let count = 0;
    this.each(rect, () => {
      count += 1;
    });
    return count;
  }

  /** How many rectangles' worth of area `rect` covers. */
  covers(rect: Rect): number {
    let sum = 0;
    this.each(rect, other => {
      const width =
        Math.min(rect.x + rect.width, other.x + other.width) - Math.max(rect.x, other.x);
      const height =
        Math.min(rect.y + rect.height, other.y + other.height) - Math.max(rect.y, other.y);
      sum += (width * height) / (other.width * other.height);
    });
    return sum;
  }
}
