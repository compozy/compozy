/** The floor of an office. Each pattern is one path, so a large office stays cheap to draw. */
import type { FloorPattern as PatternName } from "./character";
import { at, line, tile } from "./iso";

interface PatternProps {
  width: number;
  depth: number;
}

/** Boards: how wide one is, the cells between two short joints, and the shift of each next row. */
const PLANK = { wide: 0.62, every: 5.2, shift: 2.3 };
const LONG = { wide: 0.45, every: 3.7, shift: 1.45 };
const HERRINGBONE = { long: 1.26, wide: 0.42 };
const CHECKER = 0.9;
const SLAB_SIDE = 1.35;
const TILE_SIDE = 0.68;
/** One tile of this many has another shade. */
const SHADE_EVERY = 7;

const mod = (value: number, by: number) => ((value % by) + by) % by;
const area = (points: string) => `M${points.replaceAll(" ", "L")}Z`;

function boards(width: number, depth: number, along: "u" | "v", board: typeof PLANK): string {
  const [length, across] = along === "u" ? [width, depth] : [depth, width];
  const point = (a: number, b: number) => (along === "u" ? at(a, b) : at(b, a));
  const seams: string[] = [];
  for (let row = 1; (row - 1) * board.wide < across; row += 1) {
    const edge = Math.min(across, row * board.wide);
    if (edge < across) seams.push(line(point(0, edge), point(length, edge)));
    for (let a = mod(row * board.shift, board.every); a < length; a += board.every) {
      if (a > 0) seams.push(line(point(a, (row - 1) * board.wide), point(a, edge)));
    }
  }
  return seams.join("");
}

function grid(width: number, depth: number, side: number): string {
  const seams: string[] = [];
  for (let u = side; u < width; u += side) seams.push(line(at(u, 0), at(u, depth)));
  for (let v = side; v < depth; v += side) seams.push(line(at(0, v), at(width, v)));
  return seams.join("");
}

/** Every second tile, or some tiles of a quiet floor. The last row can be cut. */
function tiles(
  width: number,
  depth: number,
  side: number,
  has: (col: number, row: number) => boolean
) {
  const shapes: string[] = [];
  for (let col = 0; col * side < width; col += 1) {
    for (let row = 0; row * side < depth; row += 1) {
      if (!has(col, row)) continue;
      const [u, v] = [col * side, row * side];
      shapes.push(area(tile(u, v, Math.min(side, width - u), Math.min(side, depth - v))));
    }
  }
  return shapes.join("");
}

/** Short boards that meet at right angles. */
function herringbone(width: number, depth: number): string {
  const { long, wide } = HERRINGBONE;
  const step = long / wide;
  const seams: string[] = [];
  const cut = (u: number, v: number) => ({
    u: Math.min(width, Math.max(0, u)),
    v: Math.min(depth, Math.max(0, v)),
  });
  const seam = (u1: number, v1: number, u2: number, v2: number) => {
    const [a, b] = [cut(u1, v1), cut(u2, v2)];
    if (Math.abs(a.u - b.u) + Math.abs(a.v - b.v) < 0.05) return;
    // A board outside of the room has no seam on its edge.
    if (Math.max(u1, u2) <= 0 || Math.max(v1, v2) <= 0) return;
    if (Math.min(u1, u2) >= width || Math.min(v1, v2) >= depth) return;
    seams.push(line(at(a.u, a.v), at(b.u, b.v)));
  };
  for (let row = -step; row * wide < depth + long; row += 1) {
    for (let col = -step * 2; col * wide < width + long; col += 1) {
      const place = mod(col - row, step * 2);
      const [u, v] = [col * wide, row * wide];
      if (place === 0) {
        seam(u, v, u + long, v);
        seam(u, v, u, v + wide);
      }
      if (place === step * 2 - 1) {
        seam(u, v, u, v + long);
        seam(u, v, u + wide, v);
      }
    }
  }
  return seams.join("");
}

export function FloorPattern({ width, depth, name }: PatternProps & { name: PatternName }) {
  switch (name) {
    case "planks":
      return <path className="of-seam" d={boards(width, depth, "u", PLANK)} />;
    case "long":
      return <path className="of-seam" d={boards(width, depth, "v", LONG)} />;
    case "herringbone":
      return <path className="of-seam" d={herringbone(width, depth)} />;
    case "checker":
      return (
        <path
          className="of-tiles"
          d={tiles(width, depth, CHECKER, (col, row) => (col + row) % 2 === 0)}
        />
      );
    case "slabs":
      return (
        <>
          <path
            className="of-tiles"
            d={tiles(
              width,
              depth,
              SLAB_SIDE,
              (col, row) => (col * 5 + row * 3) % SHADE_EVERY === 0
            )}
          />
          <path className="of-seam" d={grid(width, depth, SLAB_SIDE)} />
        </>
      );
    case "tiles":
      return (
        <>
          <path
            className="of-tiles"
            d={tiles(
              width,
              depth,
              TILE_SIDE,
              (col, row) => (col * 3 + row * 5) % SHADE_EVERY === 0
            )}
          />
          <path className="of-seam" d={grid(width, depth, TILE_SIDE)} />
        </>
      );
  }
}
