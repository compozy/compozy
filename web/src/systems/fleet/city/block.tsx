/** The city block of one computer: streets, pavement, zones, and the things that stand on them. */
import { useId } from "react";

import type { GroundProps } from "../contract";
import { drawnPlan, type DrawnPlan } from "./drawn-plan";
import { CURB, inset, lotPath, onStreet, roundLotPath, sideOf, xy, type Lot } from "./geometry";
import { NightSky } from "./night";
import { groundTone, type Tone } from "./palette";
import { PavingPattern } from "./paving";
import { CityProp } from "./prop";
import { Roads } from "./roads";
import { sceneryOf } from "./scenery";
import { ZoneSurface } from "./surfaces";
import { themeOf } from "./themes";
import { Traffic } from "./traffic-art";
import { zonesOf } from "./zones";

const CORNER = 0.55;
const CURB_WIDTH = 0.13;
const LOT = { inset: 0.12, corner: 0.35 };
/** How far the shadow of a building goes over the pavement. */
const SHADOW = 0.42;

/** The front of the slab: the shape between its top and the same shape one curb lower. */
function skirt(lot: Lot): string {
  const { u, v, width, depth } = lot;
  // The widest point of a round corner is a quarter of its radius from the sharp one.
  const quarter = CORNER / 4;
  const left = onStreet(u + quarter, v + depth - quarter);
  const right = onStreet(u + width - quarter, v + quarter);
  const down = (point: { x: number; y: number }) => ({ x: point.x, y: point.y + CURB });
  return `${roundLotPath(lot, CORNER, -CURB)}M${xy(left)}L${xy(right)}L${xy(down(right))}L${xy(down(left))}Z`;
}

function shadows(plan: DrawnPlan): string {
  return plan.seats
    .map(seat => {
      const side = sideOf(seat);
      const lot = {
        u: seat.at.u - side / 2,
        v: seat.at.v - side / 2,
        width: side + SHADOW,
        depth: side + 0.08,
      };
      return seat.home ? roundLotPath(lot, side / 2) : lotPath(lot);
    })
    .join("");
}

export function CityBlock({ plan, computer, detail }: GroundProps) {
  return (
    <BlockArt
      far={detail === "far"}
      offline={computer.link === "offline"}
      plan={drawnPlan(plan)}
      tone={groundTone(computer)}
    />
  );
}

interface BlockArtProps {
  plan: DrawnPlan;
  tone: Tone;
  /** The block sleeps under a night sky. */
  offline: boolean;
  far: boolean;
}

function BlockArt({ plan, tone, offline, far }: BlockArtProps) {
  const id = useId();
  const lot: Lot = { u: 0, v: 0, width: plan.width, depth: plan.depth };
  const night = tone === "night";
  const front = onStreet(plan.width, plan.depth).x;
  // Two maps can show the same computer, so the ids do not come from it.
  const side = `${id}side`;
  const paving = `${id}paving`;
  const things = sceneryOf(plan).ground.filter(item => !far || item.tall);
  return (
    <>
      {offline ? <NightSky plan={plan} /> : null}
      <svg aria-hidden="true" className="city-art" data-tone={tone} height="1" width="1">
        <linearGradient
          gradientUnits="userSpaceOnUse"
          id={side}
          x1={front - 14}
          x2={front + 14}
          y1="0"
          y2="0"
        >
          <stop offset="0" stopColor="var(--city-curb-left)" />
          <stop offset="1" stopColor="var(--city-curb-right)" />
        </linearGradient>
        <PavingPattern id={paving} paving={themeOf(plan.computerId).paving} />
        <Roads far={far} plan={plan} />
        <path d={skirt(lot)} fill={`url(#${side})`} />
        <path d={roundLotPath(lot, CORNER)} fill="var(--city-curb)" />
        <path
          d={roundLotPath(inset(lot, CURB_WIDTH), CORNER - CURB_WIDTH / 2)}
          fill={far ? "var(--city-pave)" : `url(#${paving})`}
        />
        <path
          d={plan.families
            .map(({ area }) => roundLotPath(inset(area, LOT.inset), LOT.corner))
            .join("")}
          fill="var(--city-pave-lot)"
          fillOpacity="0.4"
        />
        {zonesOf(plan).map(zone => (
          <ZoneSurface key={zone.key} zone={zone} />
        ))}
        <path d={shadows(plan)} fill="var(--city-shadow)" fillOpacity="0.3" />
      </svg>
      <span className={far ? "city-things" : "city-things city-scenery"} data-tone={tone}>
        {things.map(({ key, ...item }) => (
          <CityProp far={far} key={key} {...item} night={night} />
        ))}
        {plan.seats.length === 0 && !far ? <Traffic night={night} plan={plan} /> : null}
      </span>
    </>
  );
}
