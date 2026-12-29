/**
 * What a raised seat hides. A leader stands on something high, and that covers the seats behind it
 * on the screen. The layout keeps those seats free. It reads the projection, not the style.
 */
import { CHILD_SIZE, LEADER_SIZE } from "../characters/poses";
import type { PlaceMetrics } from "../contract";

/** A seat in cells of the whole place. */
export interface RaisedCell {
  col: number;
  row: number;
  level: number;
  /** Its name has a second line, whatever its level. */
  twoLines?: boolean;
  /** The home of an always-on agent. Its name has a second line near the owner, at any level. */
  home?: boolean;
}

/** Screen pixels of one cell step on each side and of one level, and the room of a character. */
export interface SeatView {
  col: { x: number; y: number };
  row: { x: number; y: number };
  up: { x: number; y: number };
  clear: { x: number; y: number };
  /** The room of a name: two names on one screen row stay this far apart. */
  name: { x: number; y: number };
  /** Farther than this on the ground, no seat covers another one. */
  reach: { x: number; y: number };
}

/** Parts of a seat step that a character with its name fills on the screen. */
const CHARACTER_WIDTH = 0.8;
const CHARACTER_HEIGHT = 1.5;
const NAME_WIDTH = 0.65;
const NAME_HEIGHT = 0.6;
/**
 * World pixels of the name of a leader at a usual zoom, and of the face that it must leave free.
 * Both count from the ground point of their seat.
 */
const NAME = { half: 95, top: 10, bottom: 42 };
/** The same for a name with a second line that says where the session comes from. */
const TALL_NAME = { half: 118, top: 10, bottom: 66 };
/** The name of a home with its next check. */
const HOME_NAME = { half: 78, top: 10, bottom: 66 };
const FACE = { half: CHILD_SIZE * 0.2, top: CHILD_SIZE * -0.8, bottom: CHILD_SIZE * -0.36 };
/** Half the width of a drawn character and of its face, and their heights, in parts of its size. */
const DRAWN = { body: 0.31, face: 0.2, top: 0.8, chin: 0.36 };
/** Farther than this a name touches no face. */
const NAME_REACH = { x: TALL_NAME.half + FACE.half, y: TALL_NAME.bottom - FACE.top };
/** A name of one line can touch this much of a face. */
const FACE_SHARE = 0.3;
/** Points to test between the ground of a raised seat and its top. */
const HEIGHT_SAMPLES = 4;

export function seatView(metrics: PlaceMetrics): SeatView {
  const { seatPitch, project } = metrics;
  const zero = project({ u: 0, v: 0, level: 0 });
  const from = ({ x, y }: { x: number; y: number }) => ({ x: x - zero.x, y: y - zero.y });
  const col = from(project({ u: seatPitch.u, v: 0, level: 0 }));
  const row = from(project({ u: 0, v: seatPitch.v, level: 0 }));
  const step = {
    x: Math.min(Math.abs(col.x), Math.abs(row.x)),
    y: Math.min(Math.abs(col.y), Math.abs(row.y)),
  };
  const up = from(project({ u: 0, v: 0, level: 1 }));
  const clear = { x: step.x * CHARACTER_WIDTH, y: step.y * CHARACTER_HEIGHT };
  const name = { x: Math.abs(col.x - row.x) * NAME_WIDTH, y: step.y * NAME_HEIGHT };
  const reach = {
    x: Math.max(clear.x, name.x, NAME_REACH.x) + Math.abs(up.x),
    y: Math.max(clear.y, name.y, NAME_REACH.y, LEADER_SIZE) + Math.abs(up.y),
  };
  return { col, row, up, clear, name, reach };
}

/** True when a name hides a face that stands `x` and `y` pixels from the seat of the name. */
function nameHides(x: number, y: number, name = NAME, share = FACE_SHARE): boolean {
  const width = Math.min(name.half, x + FACE.half) - Math.max(-name.half, x - FACE.half);
  const height = Math.min(name.bottom, y + FACE.bottom) - Math.max(name.top, y + FACE.top);
  if (width <= 0 || height <= 0) return false;
  return width * height > FACE.half * 2 * (FACE.bottom - FACE.top) * share;
}

const sizeAt = (level: number) => (level > 0 ? LEADER_SIZE : CHILD_SIZE);

/**
 * True when the character in front hides the face behind it. `x` and `y` lead from the front seat
 * to the one behind it, without their levels. Two children have the distance of the style.
 */
function hidesFace(front: number, behind: number, x: number, y: number, up: SeatView["up"]) {
  if (y >= 0 || (front === 0 && behind === 0)) return false;
  const [size, other] = [sizeAt(front), sizeAt(behind)];
  const rise = front - behind;
  const feet = { x: rise * up.x - x, y: rise * up.y - y };
  return (
    Math.abs(feet.x) < size * DRAWN.body + other * DRAWN.face &&
    feet.y - size * DRAWN.top < -other * DRAWN.chin &&
    feet.y > -other * DRAWN.top
  );
}

/** True when the raised seat covers the other one, or its name meets the other name or face. */
export function covers(raised: RaisedCell, other: RaisedCell, view: SeatView): boolean {
  if (raised.level === 0 && other.level === 0 && !raised.twoLines && !raised.home) {
    return false;
  }
  const cols = other.col - raised.col;
  const rows = other.row - raised.row;
  const { col, row, up, clear, name, reach } = view;
  const flatX = cols * col.x + rows * row.x;
  const flatY = cols * col.y + rows * row.y;
  // Most pairs stand far from each other, and a place has many pairs.
  if (Math.abs(flatX) > reach.x || Math.abs(flatY) > reach.y) return false;
  if (hidesFace(raised.level, other.level, flatX, flatY, up)) return true;
  const rise = other.level - raised.level;
  const tallName = raised.twoLines ? TALL_NAME : raised.home ? HOME_NAME : null;
  if (tallName && nameHides(flatX + rise * up.x, flatY + rise * up.y, tallName, 0)) return true;
  if (raised.level <= other.level) return false;
  for (let sample = 1; sample <= HEIGHT_SAMPLES; sample += 1) {
    const height = other.level - (raised.level * sample) / HEIGHT_SAMPLES;
    const x = flatX + height * up.x;
    const y = flatY + height * up.y;
    if (Math.abs(x) < clear.x && Math.abs(y) < clear.y) return true;
    const isTop = sample === HEIGHT_SAMPLES;
    if (isTop && Math.abs(x) < name.x && Math.abs(y) < name.y) return true;
    if (isTop && nameHides(x, y)) return true;
  }
  return false;
}

export function clash(a: RaisedCell, b: RaisedCell, view: SeatView): boolean {
  return covers(a, b, view) || covers(b, a, view);
}

const isLarge = ({ level, twoLines, home }: RaisedCell) =>
  level > 0 || twoLines === true || home === true;

/** Seats that stand already. Two children never cover each other, so most pairs need no test. */
export class Standing {
  private readonly all: RaisedCell[] = [];
  /** The ones that can cover a child. */
  private readonly large: RaisedCell[] = [];

  constructor(private readonly view: SeatView) {}

  add(cell: RaisedCell): void {
    this.all.push(cell);
    if (isLarge(cell)) this.large.push(cell);
  }

  /** True when a seat here covers nobody and nobody covers it. */
  isClear(cell: RaisedCell): boolean {
    for (const other of isLarge(cell) ? this.all : this.large) {
      if (clash(cell, other, this.view)) return false;
    }
    return true;
  }
}
