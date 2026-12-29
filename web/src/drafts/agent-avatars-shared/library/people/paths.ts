/** Paths of ovals, curls and spines. */

export const oval = (cx: number, cy: number, rx: number, ry = rx) =>
  `M${cx - rx} ${cy}a${rx} ${ry} 0 1 1 ${rx * 2} 0a${rx} ${ry} 0 1 1 ${-rx * 2} 0Z`;

const round = (value: number) => Math.round(value * 10) / 10;

const pointAt = (cx: number, cy: number, rx: number, ry: number, angle: number) =>
  `${round(cx + rx * Math.cos(angle))} ${round(cy + ry * Math.sin(angle))}`;

export interface Lobes {
  cx: number;
  cy: number;
  rx: number;
  ry: number;
  count: number;
  /** Radius of a lobe, as a part of the smallest radius that fits. */
  swell?: number;
}

const TOP = -Math.PI / 2;

/** Wool, curls and puffs: round lobes on an oval. */
export function lobes({ cx, cy, rx, ry, count, swell = 1.15 }: Lobes): string {
  const step = (Math.PI * 2) / count;
  const radius = round(Math.sin(step / 2) * Math.max(rx, ry) * swell);
  const points = Array.from({ length: count + 1 }, (_, i) =>
    pointAt(cx, cy, rx, ry, TOP + i * step)
  );
  return `M${points.join(`A${radius} ${radius} 0 0 1 `)}Z`;
}

/** Spines: sharp points on an oval. */
export function spikes({
  cx,
  cy,
  rx,
  ry,
  count,
  depth,
}: Omit<Lobes, "swell"> & { depth: number }): string {
  const step = Math.PI / count;
  const points = Array.from({ length: count * 2 }, (_, i) => {
    const part = i % 2 === 0 ? 1 : depth;
    return pointAt(cx, cy, rx * part, ry * part, TOP + i * step);
  });
  return `M${points.join("L")}Z`;
}
