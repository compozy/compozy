/** The surface of the two walls: bricks, panels, paper or tiles, with a baseboard and a trim. */
import type { ReactNode } from "react";

import type { WallFinish as FinishName } from "./character";
import { HALF_WIDTH, WALL_HEIGHT } from "./iso";
import { randomOf } from "./random";
import { SLOPE, type WallSide } from "./shapes";

interface OnWallProps {
  side: WallSide;
  /** Grid cells from the back corner. */
  from: number;
  to: number;
  className?: string;
  children: ReactNode;
}

/**
 * Draws flat things on a wall. Inside, `x` goes from 0 to the width in world pixels, always to the
 * right, and `y` is 0 at the floor and negative above it.
 */
export function OnWall({ side, from, to, className, children }: OnWallProps) {
  const matrix =
    side === "left"
      ? `matrix(1 ${-SLOPE} 0 1 ${-to * HALF_WIDTH} ${to * HALF_WIDTH * SLOPE})`
      : `matrix(1 ${SLOPE} 0 1 ${from * HALF_WIDTH} ${from * HALF_WIDTH * SLOPE})`;
  return (
    <g className={className} transform={matrix}>
      {children}
    </g>
  );
}

const BASEBOARD = 9;
const TRIM = 5;
const RAIL = 3;
const BRICK = { width: 19, height: 8, every: 62, row: 11 };
const PANEL = { height: 36, every: 21, inset: 4 };
const STRIPE = { every: 26, width: 11 };
const TILE = { height: 48, side: 12 };
const BAND = 44;
const BLOCK = { width: 60, height: 44, dot: 6 };
const BOARD = 12;

const box = (x: number, top: number, width: number, height: number) =>
  `M${x.toFixed(1)} ${-top}h${width.toFixed(1)}v${height}h${(-width).toFixed(1)}z`;

/** The positions 0, `every`, `every * 2`… before `end`. */
const steps = (every: number, end: number, start = 0) =>
  Array.from(
    { length: Math.max(0, Math.ceil((end - start) / every)) },
    (_, i) => start + i * every
  );

/** Places where the plaster is gone and the bricks show. */
function bricks(width: number, seed: string): string {
  const random = randomOf(seed);
  const rows = Math.floor((WALL_HEIGHT - BASEBOARD - TRIM) / BRICK.row);
  return steps(BRICK.every, width - BRICK.width * 3, BRICK.width)
    .flatMap(start => {
      const x = start + random() * BRICK.every * 0.4;
      const row = Math.floor(random() * (rows - 2));
      const count = 2 + Math.floor(random() * 3);
      return Array.from({ length: count }, (_, index) => {
        const line = row + Math.floor(index / 2);
        const shift = (line % 2) * (BRICK.width / 2) + (index % 2) * (BRICK.width + 3);
        return box(x + shift, BASEBOARD + 6 + (line + 1) * BRICK.row, BRICK.width, BRICK.height);
      });
    })
    .join("");
}

function Finish({ name, width, seed }: { name: FinishName; width: number; seed: string }) {
  switch (name) {
    case "brick":
      return <path className="of-wall-dark" d={bricks(width, seed)} />;
    case "panel": {
      const inner = PANEL.height - BASEBOARD - PANEL.inset * 2;
      return (
        <>
          <path className="of-wall-dark" d={box(0, PANEL.height, width, PANEL.height)} />
          <path
            className="of-wall-line"
            d={steps(PANEL.every, width - PANEL.every, PANEL.inset)
              .map(x => box(x, PANEL.height - PANEL.inset, PANEL.every - PANEL.inset * 2, inner))
              .join("")}
          />
          <path className="of-wall-light" d={box(0, PANEL.height + RAIL, width, RAIL)} />
        </>
      );
    }
    case "stripe":
      return (
        <path
          className="of-wall-dark"
          d={steps(STRIPE.every, width - STRIPE.width, STRIPE.width)
            .map(x => box(x, WALL_HEIGHT, STRIPE.width, WALL_HEIGHT))
            .join("")}
        />
      );
    case "tile":
      return (
        <>
          <path className="of-wall-light" d={box(0, TILE.height, width, TILE.height)} />
          <path
            className="of-wall-line"
            d={
              steps(TILE.side, width, TILE.side)
                .map(x => `M${x} 0V${-TILE.height}`)
                .join("") +
              steps(TILE.side, TILE.height + 1, TILE.side)
                .map(y => `M0 ${-y}H${width.toFixed(1)}`)
                .join("")
            }
          />
        </>
      );
    case "band":
      return (
        <>
          <path className="of-wall-dark" d={box(0, BAND, width, BAND)} />
          <path className="of-wall-light" d={box(0, BAND + RAIL, width, RAIL)} />
        </>
      );
    case "blocks": {
      const seams = steps(BLOCK.width, width, BLOCK.width);
      const holes = steps(BLOCK.width, width - BLOCK.dot, BLOCK.dot * 1.5);
      return (
        <>
          <path
            className="of-wall-line"
            d={
              seams.map(x => `M${x} 0V${-WALL_HEIGHT}`).join("") +
              `M0 ${-BLOCK.height - BASEBOARD}H${width.toFixed(1)}`
            }
          />
          <path
            className="of-wall-dot"
            d={holes
              .flatMap(x =>
                [WALL_HEIGHT - BLOCK.dot * 2, BLOCK.height].map(
                  y => `M${x} ${-y}h0M${x + BLOCK.width - BLOCK.dot * 3} ${-y}h0`
                )
              )
              .join("")}
          />
        </>
      );
    }
    case "boards":
      return (
        <path
          className="of-wall-line"
          d={steps(BOARD, WALL_HEIGHT - TRIM, BASEBOARD + BOARD)
            .map(y => `M0 ${-y}H${width.toFixed(1)}`)
            .join("")}
        />
      );
  }
}

interface WallFinishProps {
  side: WallSide;
  /** Grid cells. */
  length: number;
  name: FinishName;
  seed: string;
}

export function WallFinish({ side, length, name, seed }: WallFinishProps) {
  const width = length * HALF_WIDTH;
  return (
    <OnWall from={0} side={side} to={length}>
      <Finish name={name} seed={`${seed}:${side}`} width={width} />
      <path className="of-wall-shade" d={box(0, WALL_HEIGHT, width, TRIM)} />
      <path className="of-baseboard" d={box(0, BASEBOARD, width, BASEBOARD)} />
    </OnWall>
  );
}
