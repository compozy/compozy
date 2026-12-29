/**
 * Closed outlines of land. An outline stays between two safe lines: a rounded box that holds every
 * seat, and the oval through the corners of that box. Soft waves move it between the two, which
 * makes capes and bays. The waves depend on a seed only, so the coast of a computer keeps its
 * character when the island grows by one step.
 */
import type { Area, Point } from "./geometry";
import { onGround } from "./geometry";
import { chance } from "./random";

export interface Cape {
  /** Radians on the grid: 0 is the `u` side and a quarter turn is the `v` side. */
  angle: number;
  /** Half of its width in grid cells. */
  reach: number;
}

export interface LandShape {
  area: Area;
  seed: string;
  /** Grid cells that round the corners. */
  corner: number;
  /** Grid cells that the box grows on each side. */
  pad: number;
  /** Most grid cells between the box and a cape. */
  bulge: number;
  /** Sides that always have land outside the box, for things that stand there. */
  capes?: readonly Cape[];
}

const TURN = Math.PI * 2;
const FIRST_WAVE = 2;
const BASE_WAVES = 5;
/** Grid cells of size that add one more wave to a coast. */
const CELLS_PER_WAVE = 3.5;
/** Outline points for each grid cell of the box perimeter. */
const DENSITY = 4;
const FEWEST_POINTS = 56;
const HALVINGS = 18;
/** Ripple of the whole coast, in grid cells. */
const RIPPLE = 0.09;

/** Grid cells from a point to the edge of a rounded box around zero. Negative is inside. */
function boxDistance(u: number, v: number, halfU: number, halfV: number, corner: number): number {
  const du = Math.abs(u) - halfU + corner;
  const dv = Math.abs(v) - halfV + corner;
  return Math.hypot(Math.max(du, 0), Math.max(dv, 0)) + Math.min(Math.max(du, dv), 0) - corner;
}

export class Land {
  readonly center: { u: number; v: number };
  readonly halfU: number;
  readonly halfV: number;
  private readonly corner: number;
  private readonly waves: readonly { count: number; size: number; phase: number }[];

  private readonly reaches = new Map<number, { box: number; coast: number }>();

  constructor(readonly shape: LandShape) {
    const { area, pad, seed } = shape;
    this.center = { u: area.u + area.width / 2, v: area.v + area.depth / 2 };
    this.halfU = area.width / 2 + pad;
    this.halfV = area.depth / 2 + pad;
    this.corner = Math.min(shape.corner, this.halfU, this.halfV);
    const count = BASE_WAVES + Math.floor((area.width + area.depth) / 2 / CELLS_PER_WAVE);
    this.waves = Array.from({ length: count }, (_, index) => ({
      count: FIRST_WAVE + index,
      size: 1 / Math.sqrt(1 + index * 0.5),
      phase: chance(seed, "wave", index) * TURN,
    }));
  }

  /** Grid cells from a point to the nearest edge of the box. Below zero it is outside. */
  depthAt(u: number, v: number): number {
    const [du, dv] = [u - this.center.u, v - this.center.v];
    return -boxDistance(du, dv, this.halfU, this.halfV, this.corner);
  }

  /** Grid cells along an angle to the box, and to the coast. Every outline asks the same angles. */
  reach(angle: number): { box: number; coast: number } {
    const known = this.reaches.get(angle);
    if (known) return known;
    const reach = this.measure(angle);
    this.reaches.set(angle, reach);
    return reach;
  }

  private measure(angle: number): { box: number; coast: number } {
    const du = Math.cos(angle) * this.halfU;
    const dv = Math.sin(angle) * this.halfV;
    const length = Math.hypot(du, dv);
    let [low, high] = [0, 2];
    for (let step = 0; step < HALVINGS; step += 1) {
      const middle = (low + high) / 2;
      const distance = boxDistance(du * middle, dv * middle, this.halfU, this.halfV, this.corner);
      if (distance < 0) low = middle;
      else high = middle;
    }
    const box = low * length;
    const oval = Math.SQRT2 * length;
    const room = Math.min(Math.max(0, oval - box), this.shape.bulge);
    const ripple = Math.sin(angle * this.waves.length * 3 + this.waves[0]!.phase) * RIPPLE;
    return { box, coast: box + room * this.share(angle, length) + RIPPLE + ripple };
  }

  /** From 0 at a bay to 1 at a cape. */
  private share(angle: number, length: number): number {
    let sum = 0;
    for (const { count, size, phase } of this.waves) sum += Math.sin(angle * count + phase) * size;
    const wave = 1 / (1 + Math.exp(-sum * 1.5));
    return (this.shape.capes ?? []).reduce((most, cape) => {
      const turn = Math.abs(((angle - cape.angle + TURN * 1.5) % TURN) - Math.PI);
      const inside = Math.exp(-(((turn * length) / cape.reach) ** 4));
      return Math.max(most, inside);
    }, wave);
  }

  /** Grid point at some cells from the center. */
  at(angle: number, cells: number): { u: number; v: number } {
    const du = Math.cos(angle) * this.halfU;
    const dv = Math.sin(angle) * this.halfV;
    const scale = cells / Math.hypot(du, dv);
    return { u: this.center.u + du * scale, v: this.center.v + dv * scale };
  }

  /** The angle of a grid point, and its cells to the coast on the line from the center. */
  whereIs(u: number, v: number): { angle: number; edge: number } {
    const [du, dv] = [u - this.center.u, v - this.center.v];
    const angle = Math.atan2(dv / this.halfV, du / this.halfU);
    return { angle, edge: this.reach(angle).coast - Math.hypot(du, dv) };
  }

  /** Screen points of the coast, clockwise. `grow` moves it outward by grid cells. */
  trace(drop = 0, grow: number | ((angle: number) => number) = 0): Point[] {
    const perimeter = (this.halfU + this.halfV) * 4;
    const count = Math.max(FEWEST_POINTS, Math.ceil(perimeter * DENSITY));
    return Array.from({ length: count }, (_, index) => {
      const angle = (index / count) * TURN;
      const { u, v } = this.at(
        angle,
        this.reach(angle).coast + (typeof grow === "number" ? grow : grow(angle))
      );
      const { x, y } = onGround(u, v);
      return { x, y: y + drop };
    });
  }
}

const round = (value: number) => Math.round(value * 10) / 10;
export const spot = ({ x, y }: Point) => `${round(x)} ${round(y)}`;

/** A smooth closed path near the points. */
export function closedPath(points: readonly Point[]): string {
  const middle = (index: number): Point => {
    const a = points[index % points.length]!;
    const b = points[(index + 1) % points.length]!;
    return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 };
  };
  const curves = points.map((_, index) => {
    const corner = points[(index + 1) % points.length]!;
    return `Q${spot(corner)} ${spot(middle(index + 1))}`;
  });
  return `M${spot(middle(0))}${curves.join("")}Z`;
}
