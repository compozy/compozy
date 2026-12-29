/** The front of raised land: blocks of rock under a lip of grass. Drawn from an outline. */
import type { Point } from "./geometry";
import { closedPath, spot } from "./outline";
import { chance } from "./random";

export interface Relief {
  /** Everything together, for the ink line around it. */
  silhouette: string;
  light: string;
  middle: string;
  dark: string;
  /** The lower and darker part of some blocks. */
  foot: string;
  cracks: string;
  /** Grass that hangs over the edge. */
  lip: string;
  top: string;
}

export interface ReliefOptions {
  seed: string;
  /** Pixels of a rock block along the edge. */
  block: { min: number; max: number };
  /** Pixels that the lower end of a block can differ. */
  jag: number;
  lip: number;
}

/** Length of one tongue of the grass lip. Pixels. */
const TONGUE = 9;
const LIP_STEPS = 3;
const LIP_WAVE = 0.55;
/** An edge that turns this little to the viewer shows no rock. */
const FACING = 0.04;
const FOOT_SHARE = 0.4;
const FOOT_CHANCE = 0.55;

interface Run {
  from: number;
  to: number;
}

const mix = (a: Point, b: Point, share: number): Point => ({
  x: a.x + (b.x - a.x) * share,
  y: a.y + (b.y - a.y) * share,
});
const line = (points: readonly Point[]) => `M${points.map(spot).join("L")}Z`;

/** The parts of a clockwise outline that face the viewer. */
function frontRuns(top: readonly Point[]): Run[] {
  const count = top.length;
  const faces = (index: number) => {
    const a = top[index % count]!;
    const b = top[(index + 1) % count]!;
    return a.x - b.x > FACING * Math.hypot(a.x - b.x, a.y - b.y);
  };
  const start = Array.from({ length: count }, (_, index) => index).find(
    index => faces(index) && !faces((index + count - 1) % count)
  );
  if (start === undefined) return [];
  const runs: Run[] = [];
  for (let index = start; index < start + count; index += 1) {
    if (!faces(index)) continue;
    const last = runs.at(-1);
    if (last && last.to === index) last.to = index + 1;
    else runs.push({ from: index, to: index + 1 });
  }
  return runs;
}

function blocksOf(run: Run, top: readonly Point[], options: ReliefOptions): Run[] {
  const { block, seed } = options;
  const blocks: Run[] = [];
  let from = run.from;
  let length = 0;
  const size = (index: number) =>
    block.min + (block.max - block.min) * chance(seed, "block", index % top.length);
  for (let index = run.from; index < run.to; index += 1) {
    const a = top[index % top.length]!;
    const b = top[(index + 1) % top.length]!;
    length += Math.hypot(b.x - a.x, b.y - a.y);
    if (length < size(from) && index + 1 < run.to) continue;
    blocks.push({ from, to: index + 1 });
    from = index + 1;
    length = 0;
  }
  return blocks;
}

/** `base` has one point below each point of `top`. */
export function relief(
  top: readonly Point[],
  base: readonly Point[],
  options: ReliefOptions
): Relief {
  const { seed, jag, lip } = options;
  const at = (points: readonly Point[], index: number) => points[index % points.length]!;
  const tones = { light: "", middle: "", dark: "" };
  let [foot, cracks, grass, whole] = ["", "", "", ""];
  for (const run of frontRuns(top)) {
    for (const block of blocksOf(run, top, options)) {
      const id = block.from % top.length;
      const indexes = Array.from({ length: block.to - block.from + 1 }, (_, i) => block.from + i);
      const down = (chance(seed, "jag", id) - 0.35) * jag;
      const lower = indexes.map((index, i) => {
        const edge = i === 0 || i === indexes.length - 1;
        const { x, y } = at(base, index);
        return { x, y: y + (edge ? 0 : down) };
      });
      const upper = indexes.map(index => at(top, index));
      const shape = line([...upper, ...[...lower].reverse()]);
      const [a, b] = [upper[0]!, upper.at(-1)!];
      // The light comes from the upper left.
      const toLeft = (b.y - a.y) / Math.max(1, Math.hypot(b.x - a.x, b.y - a.y));
      const shade = -toLeft * 0.9 + (chance(seed, "tone", id) - 0.5) * 1.1;
      tones[shade > 0.3 ? "light" : shade > -0.3 ? "middle" : "dark"] += shape;
      whole += shape;
      cracks += `M${spot(mix(b, lower.at(-1)!, 0.12))}L${spot(lower.at(-1)!)}`;
      if (chance(seed, "foot", id) < FOOT_CHANCE) {
        const cut = FOOT_SHARE + chance(seed, "cut", id) * 0.25;
        foot += line([
          ...upper.map((point, i) => mix(point, lower[i]!, cut)),
          ...[...lower].reverse(),
        ]);
      }
    }
    const edge: Point[] = [];
    for (let index = run.from; index < run.to; index += 1) {
      for (let step = 0; step < LIP_STEPS; step += 1) {
        edge.push(mix(at(top, index), at(top, index + 1), step / LIP_STEPS));
      }
    }
    edge.push(at(top, run.to));
    let length = 0;
    const phase = chance(seed, "lip", run.from % top.length) * Math.PI;
    const under = edge.map((point, index) => {
      const before = edge[Math.max(0, index - 1)]!;
      length += Math.hypot(point.x - before.x, point.y - before.y);
      const wave = Math.abs(Math.sin(length / TONGUE + phase + Math.sin(length / 31)));
      const ends = Math.min(1, index / 4, (edge.length - 1 - index) / 4);
      return { x: point.x, y: point.y + lip * ends * (1 - LIP_WAVE + LIP_WAVE * wave) };
    });
    grass += line([...edge, ...under.reverse()]);
  }
  const face = closedPath(top);
  return { ...tones, foot, cracks, lip: grass, top: face, silhouette: whole + face };
}
