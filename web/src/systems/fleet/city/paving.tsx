/** The stones of the pavement. One small tile repeats in the angle of the ground. */
import { HALF_HEIGHT, HALF_WIDTH, SHOP_HEIGHT } from "./geometry";
import type { Paving } from "./themes";

interface Tile {
  /** Side of the repeated tile in grid units. */
  side: number;
  joints: string;
  /** Some stones are a little lighter or darker, so the pavement is not one flat paint. */
  lit: string;
  dark: string;
  line: number;
}

const TILES: Readonly<Record<Paving, Tile>> = {
  slab: {
    side: 1.6,
    joints: "M0 0H1.6M0 .8H1.6M0 0V.8M.8 0V.8M.4 .8V1.6M1.2 .8V1.6",
    lit: "M.8 0H1.6V.8H.8Z",
    dark: "M.4 .8H1.2V1.6H.4Z",
    line: 0.026,
  },
  tile: {
    side: 1.2,
    joints: "M0 0H1.2M0 .6H1.2M0 0V1.2M.6 0V1.2",
    lit: "M0 0H.6V.6H0Z",
    dark: "M.6 .6H1.2V1.2H.6Z",
    line: 0.026,
  },
  plank: {
    side: 1.5,
    joints:
      "M0 0H1.5M0 .25H1.5M0 .5H1.5M0 .75H1.5M0 1H1.5M0 1.25H1.5M.5 0V.25M1.1 .25V.5M.3 .5V.75M.9 .75V1M.2 1V1.25M1.3 1.25V1.5",
    lit: "M.5 0H1.5V.25H.5ZM.3 .5H1.5V.75H.3Z",
    dark: "M0 .25H1.1V.5H0ZM.2 1H1.5V1.25H.2Z",
    line: 0.02,
  },
  cobble: {
    side: 1.2,
    joints:
      "M0 0H1.2M0 .3H1.2M0 .6H1.2M0 .9H1.2M.2 0V.3M.6 0V.3M1 0V.3M0 .3V.6M.4 .3V.6M.8 .3V.6M.2 .6V.9M.6 .6V.9M1 .6V.9M0 .9V1.2M.4 .9V1.2M.8 .9V1.2",
    lit: "M.2 0H.6V.3H.2ZM.8 .3H1.2V.6H.8ZM.6 .6H1V.9H.6Z",
    dark: "M.4 .3H.8V.6H.4ZM0 .9H.4V1.2H0ZM1 0H1.2V.3H1Z",
    line: 0.03,
  },
};

const GROUND = `matrix(${HALF_WIDTH} ${HALF_HEIGHT} ${-HALF_WIDTH} ${HALF_HEIGHT} 0 ${SHOP_HEIGHT})`;

export function PavingPattern({ id, paving }: { id: string; paving: Paving }) {
  const { side, joints, lit, dark, line } = TILES[paving];
  return (
    <pattern
      height={side}
      id={id}
      patternTransform={GROUND}
      patternUnits="userSpaceOnUse"
      width={side}
    >
      <path d={`M0 0H${side}V${side}H0Z`} fill="var(--city-pave)" />
      <path d={lit} fill="var(--city-pave-lot)" />
      <path d={dark} fill="var(--city-pave-dark)" />
      <path
        d={joints}
        fill="none"
        stroke="var(--city-pave-joint)"
        strokeOpacity="0.5"
        strokeWidth={line}
      />
    </pattern>
  );
}
