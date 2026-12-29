/** The pictures of an office: things on the walls, things on the floor and the rugs. */
import { floorArt, wallArt } from "./art";
import type { Rug } from "./floor-plan";
import { at, HALF_HEIGHT, HALF_WIDTH, tile } from "./iso";
import { cornerOf, placedBox, type Placed, type WallThing } from "./wall-plan";
import { OnWall } from "./wall-finish";

function FloorThing({ thing }: { thing: Placed }) {
  const { url, width, height } = floorArt(thing.name);
  const { x, y } = cornerOf(thing);
  const place = thing.turned
    ? { transform: `translate(${(x + width).toFixed(1)} ${y.toFixed(1)}) scale(-1 1)` }
    : { x, y };
  return <image height={height} href={url} width={width} {...place} />;
}

/** How near to the viewer a thing stands. */
const front = (thing: Placed) => {
  const { u, v, width, depth } = placedBox(thing);
  return u + v + (width + depth) / 2;
};

/** From the back to the front. */
export function FloorThings({ things }: { things: readonly Placed[] }) {
  const ordered = [...things].sort((a, b) => front(a) - front(b));
  return (
    <>
      {ordered.map(thing => (
        <FloorThing key={`${thing.name}:${thing.u}:${thing.v}`} thing={thing} />
      ))}
    </>
  );
}

export function WallThings({ things }: { things: readonly WallThing[] }) {
  return (
    <>
      {things.map(({ side, from, to, high, name }) => {
        if (!name) return null;
        const { url, width, height, left, top } = wallArt(name);
        return (
          <OnWall from={from} key={`${side}:${name}`} side={side} to={to}>
            <image height={height} href={url} width={width} x={-left} y={-high - top} />
          </OnWall>
        );
      })}
    </>
  );
}

const RUG = { reach: 0.16, line: 0.02, stripe: 0.34 };

/** A circle on the grid is an ellipse on the screen. */
const ROUND = Math.SQRT2;

export function RugArt({ rug, far }: { rug: Rug; far: boolean }) {
  const { u, v, width, depth, kind } = rug;
  if (kind === "round") {
    const { x, y } = at(u + width / 2, v + depth / 2);
    const radius = (Math.max(width, depth) / 2 + RUG.reach) * ROUND;
    const ring = (share: number, className: string) => (
      <ellipse
        className={className}
        cx={x}
        cy={y}
        rx={radius * HALF_WIDTH * share}
        ry={radius * HALF_HEIGHT * share}
      />
    );
    return (
      <>
        {ring(1, "of-mat")}
        {far ? null : ring(0.86, "of-mat-line")}
        {far ? null : ring(0.6, "of-mat-line")}
      </>
    );
  }
  const rows = kind === "stripes" ? Math.floor(depth / RUG.stripe / 2) : 0;
  return (
    <>
      <polygon className="of-mat of-mat-square" points={tile(u, v, width, depth)} />
      {far || kind !== "border" ? null : (
        <polygon
          className="of-mat-line"
          points={tile(u + RUG.line, v + RUG.line, width - RUG.line * 2, depth - RUG.line * 2)}
        />
      )}
      {far
        ? null
        : Array.from({ length: rows }, (_, row) => (
            <polygon
              className="of-mat-stripe"
              key={row}
              points={tile(u - 0.1, v + RUG.stripe * (row * 2 + 0.5), width + 0.2, RUG.stripe)}
            />
          ))}
    </>
  );
}

const MAT = { from: 0.35, depth: 0.75, inset: 0.15 };

/** The mat before a door. */
export function DoorMat({ door: { side, from, to } }: { door: WallThing }) {
  const [start, length] = [from + MAT.inset, to - from - MAT.inset * 2];
  return (
    <polygon
      className="of-mat"
      points={
        side === "left"
          ? tile(MAT.from, start, MAT.depth, length)
          : tile(start, MAT.from, length, MAT.depth)
      }
    />
  );
}
