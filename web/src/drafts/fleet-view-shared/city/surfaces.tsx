/** The flat ground of the zones: grass, water, stone, sand and painted lines. */
import { HALF_HEIGHT, HALF_WIDTH, inset, onStreet, roundLotPath, xy, type Lot } from "./geometry";
import type { Patch, Surface } from "./zone-kit";
import type { Zone } from "./zones";

/** Corner of a painted lot, in grid units. */
const CORNER = 0.16;
/** The stone edge of water, in grid units. */
const BANK = 0.06;
const MARK_WIDTH = 1.6;

const fillOf = (surface: Surface) => `var(--city-${surface})`;

type Place = (u: number, v: number) => { x: number; y: number };

function placeIn({ u, v, turned }: Zone): Place {
  return (a, b) => (turned ? onStreet(u + b, v + a) : onStreet(u + a, v + b));
}

function lotIn({ u, v, turned }: Zone, [a, b, w, d]: readonly number[]): Lot {
  return turned
    ? { u: u + b!, v: v + a!, width: d!, depth: w! }
    : { u: u + a!, v: v + b!, width: w!, depth: d! };
}

const lineOf = (place: Place, points: readonly (readonly [number, number])[]) =>
  `M${points.map(([u, v]) => xy(place(u, v))).join("L")}`;

const ellipse = (radius: number) => ({
  rx: radius * HALF_WIDTH * Math.SQRT2,
  ry: radius * HALF_HEIGHT * Math.SQRT2,
});

function PatchArt({ patch, zone }: { patch: Patch; zone: Zone }) {
  const place = placeIn(zone);
  switch (patch.shape) {
    case "lot": {
      const lot = lotIn(zone, patch.box);
      const corner = Math.min(CORNER, lot.width / 3, lot.depth / 3);
      return (
        <>
          <path d={roundLotPath(lot, corner)} fill={fillOf(patch.fill)} />
          {patch.fill === "water" ? (
            <path
              d={roundLotPath(inset({ ...lot, u: lot.u + BANK, v: lot.v + BANK }, BANK), corner)}
              fill="var(--city-water-lit)"
            />
          ) : null}
        </>
      );
    }
    case "disc": {
      const { x, y } = place(...patch.at);
      return (
        <>
          <ellipse cx={x} cy={y} {...ellipse(patch.radius)} fill={fillOf(patch.fill)} />
          {patch.fill === "water" ? (
            <ellipse
              cx={x}
              cy={y + BANK * HALF_HEIGHT * 2}
              {...ellipse(patch.radius - BANK * 2)}
              fill="var(--city-water-lit)"
            />
          ) : null}
        </>
      );
    }
    case "way":
      return (
        <path
          d={lineOf(place, patch.points)}
          fill="none"
          stroke={fillOf(patch.fill)}
          strokeLinecap="round"
          strokeLinejoin="round"
          strokeWidth={patch.width}
        />
      );
    case "marks":
      return (
        <path
          d={patch.lines.map(line => lineOf(place, line)).join("")}
          fill="none"
          stroke="var(--city-mark)"
          strokeWidth={MARK_WIDTH}
        />
      );
    case "ring": {
      const { x, y } = place(...patch.at);
      return (
        <ellipse
          cx={x}
          cy={y}
          {...ellipse(patch.radius)}
          fill="none"
          stroke="var(--city-mark)"
          strokeWidth={MARK_WIDTH}
        />
      );
    }
  }
}

export function ZoneSurface({ zone }: { zone: Zone }) {
  const lot: Lot = { u: zone.u, v: zone.v, width: zone.width, depth: zone.depth };
  return (
    <>
      <path d={roundLotPath(inset(lot, -0.05), CORNER)} fill="var(--city-curb)" fillOpacity="0.7" />
      {zone.plan.ground.map(patch => (
        <PatchArt key={JSON.stringify(patch)} patch={patch} zone={zone} />
      ))}
    </>
  );
}
