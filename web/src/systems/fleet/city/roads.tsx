/** The two streets along the front of a block. They cross at the front corner and fade away. */
import { useId } from "react";

import type { DrawnPlan } from "./drawn-plan";
import { CURB, lotPath, onStreet, ROAD, xy, type Lot, type Point } from "./geometry";
import { themeOf } from "./themes";
import { type Side, lengthOf, ENDS, roadBox, LANE } from "./streets";

/** Part of a street that fades at each end, in grid units. */
const FADE = { back: 1.6, front: 0.95 };
const DASH = { length: 0.34, step: 0.78, width: 0.05 };
const STRIPES = 5;
const STRIPE = { gap: 0.1, length: 0.36, width: 0.11 };
const RAILS = [-0.13, 0.13];
const DRAINS = { step: 3.1, width: 0.2, depth: 0.07 };

const middleOf = ({ u, v, width, depth }: Lot): Point =>
  onStreet(u + width / 2, v + depth / 2, -CURB);

/** A paint that goes away at both ends. It costs much less than a mask while the map moves. */
function Fade({ id, color, line, share }: FadeProps) {
  return (
    <linearGradient
      gradientUnits="userSpaceOnUse"
      id={id}
      x1={line[0].x}
      x2={line[1].x}
      y1={line[0].y}
      y2={line[1].y}
    >
      <stop offset="0" stopColor={color} stopOpacity="0" />
      <stop offset={share[0]} stopColor={color} />
      <stop offset={share[1]} stopColor={color} />
      <stop offset="1" stopColor={color} stopOpacity="0" />
    </linearGradient>
  );
}

interface FadeProps {
  id: string;
  color: string;
  line: readonly [Point, Point];
  share: readonly [number, number];
}

function Street({ plan, side, far }: { plan: DrawnPlan; side: Side; far: boolean }) {
  const length = lengthOf(plan, side);
  const [start, end] = [-ENDS.back, length + ROAD + ENDS.front];
  const id = useId();
  const full = end - start;
  const line = [
    middleOf(roadBox(plan, side, start, start, 0, ROAD)),
    middleOf(roadBox(plan, side, end, end, 0, ROAD)),
  ] as const;
  const share = [FADE.back / full, 1 - FADE.front / full] as const;
  const box = (from: number, to: number, low: number, high: number) =>
    lotPath(roadBox(plan, side, from, to, low, high), -CURB);
  const tram = themeOf(plan.computerId).traffic.startsWith("tram");
  const marks: string[] = [];
  const stop = length - STRIPE.length - STRIPE.gap * 2;
  if (!far) {
    for (let from = start; from + DASH.length < stop - DASH.length; from += DASH.step) {
      marks.push(
        box(from, from + DASH.length, LANE.line - DASH.width / 2, LANE.line + DASH.width / 2)
      );
    }
  }
  for (let index = 0; index < STRIPES; index += 1) {
    const low = ((index + 0.5) / STRIPES) * ROAD - STRIPE.width / 2;
    marks.push(
      box(length - STRIPE.length - STRIPE.gap, length - STRIPE.gap, low, low + STRIPE.width)
    );
  }
  const drains: string[] = [];
  for (let from = DRAINS.step / 2; from < length - 1; from += DRAINS.step) {
    drains.push(box(from, from + DRAINS.width, 0.03, 0.03 + DRAINS.depth));
  }
  const edge = (low: number) => {
    const lot = roadBox(plan, side, start, end, low, low);
    const far = { u: lot.u + lot.width, v: lot.v + lot.depth };
    return `M${xy(onStreet(lot.u, lot.v, -CURB))}L${xy(onStreet(far.u, far.v, -CURB))}`;
  };
  const rails = RAILS.map(rail => edge(LANE.drive + rail)).join("");
  return (
    <>
      <Fade color="var(--city-road)" id={id} line={line} share={share} />
      <Fade color="var(--city-road-line)" id={`${id}-line`} line={line} share={share} />
      <path d={box(start, end, -0.3, ROAD)} fill={`url(#${id})`} />
      <path
        d={edge(ROAD)}
        fill="none"
        stroke={`url(#${id}-line)`}
        strokeOpacity="0.5"
        strokeWidth="1.6"
      />
      {tram ? (
        <path
          d={rails}
          fill="none"
          stroke={`url(#${id}-line)`}
          strokeOpacity="0.7"
          strokeWidth="1.5"
        />
      ) : null}
      <path d={marks.join("")} fill={`url(#${id}-line)`} fillOpacity="0.8" />
      {far ? null : <path d={drains.join("")} fill="var(--city-shadow)" fillOpacity="0.55" />}
    </>
  );
}

export function Roads({ plan, far }: { plan: DrawnPlan; far: boolean }) {
  return (
    <>
      <Street far={far} plan={plan} side="v" />
      <Street far={far} plan={plan} side="u" />
    </>
  );
}
