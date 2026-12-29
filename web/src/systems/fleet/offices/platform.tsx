/** The raised floor of a leader, with steps at its side. */
import type { GridPoint } from "../contract";
import { at, LEVEL, PLATFORM, polygon, tile, type Point } from "./iso";

const STEP_RISE = 16;
const STEP_RUN = 0.34;
/** The steps, from the middle of the platform. Grid cells. */
const STEPS = { from: -0.8, to: 0.3 };

interface BlockBox {
  u: number;
  v: number;
  width: number;
  depth: number;
  height: number;
}

/** A box on the floor: its two sides that we see, and its top. */
function Box({ u, v, width, depth, height }: BlockBox) {
  const face = (a: Point, b: Point) =>
    polygon(a, b, { x: b.x, y: b.y + height }, { x: a.x, y: a.y + height });
  const front = at(u + width, v + depth, height);
  return (
    <>
      <polygon
        className="of-edge"
        fill="var(--of-side-left)"
        points={face(at(u, v + depth, height), front)}
      />
      <polygon
        className="of-edge"
        fill="var(--of-side-right)"
        points={face(front, at(u + width, v, height))}
      />
      <polygon
        className="of-edge"
        fill="var(--of-wall-right)"
        points={tile(u, v, width, depth, height)}
      />
    </>
  );
}

export function Platform({ seat, steps }: { seat: GridPoint; steps: boolean }) {
  const height = seat.level * LEVEL;
  const { u, v } = seat;
  const count = steps ? Math.max(0, Math.round(height / STEP_RISE) - 1) : 0;
  return (
    <>
      <Box
        depth={PLATFORM * 2}
        height={height}
        u={u - PLATFORM}
        v={v - PLATFORM}
        width={PLATFORM * 2}
      />
      {Array.from({ length: count }, (_, index) => (
        <Box
          depth={STEPS.to - STEPS.from}
          height={height * (1 - (index + 1) / (count + 1))}
          key={index}
          u={u + PLATFORM + index * STEP_RUN}
          v={v + STEPS.from}
          width={STEP_RUN}
        />
      ))}
    </>
  );
}
