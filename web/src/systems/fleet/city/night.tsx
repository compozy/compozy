/** A piece of night sky behind a computer that is offline. Its block sleeps under a moon. */
import { useId } from "react";

import type { DrawnPlan } from "./drawn-plan";
import { CURB, onStreet, xy, type Point } from "./geometry";
import { skyRise } from "./rise";

const STARS: readonly (Point & { r: number })[] = [
  { x: 0.2, y: 0.4, r: 1.6 },
  { x: 0.3, y: 0.2, r: 1.2 },
  { x: 0.42, y: 0.1, r: 1.5 },
  { x: 0.63, y: 0.13, r: 1.2 },
  { x: 0.87, y: 0.44, r: 1.5 },
];
const MOON = "M7 -13A14 14 0 1 0 13 8A11.5 11.5 0 0 1 7 -13Z";
const CLOUD = "M-24 7C-32 7 -32 -3 -23 -3C-21 -12 -7 -14 -3 -6C3 -11 14 -8 14 -1C24 -3 27 7 18 7Z";

export function NightSky({ plan }: { plan: DrawnPlan }) {
  const { width, depth } = plan;
  const left = onStreet(0, depth, -CURB);
  const right = onStreet(width, 0, -CURB);
  const front = onStreet(width, depth, -CURB);
  const top = -skyRise(plan);
  const span = right.x - left.x;
  const middle = (left.x + right.x) / 2;
  const at = ({ x, y }: Point) => ({ x: left.x + span * x, y: top + (left.y - top) * y });
  const moon = at({ x: 0.76, y: 0.26 });
  const cloud = at({ x: 0.24, y: 0.58 });
  const id = useId();
  const sky =
    `M${xy(left)}C${xy({ x: left.x, y: left.y - span * 0.32 })} ${xy({ x: middle - span * 0.3, y: top })} ${xy({ x: middle, y: top })}` +
    `S${xy({ x: right.x, y: right.y - span * 0.32 })} ${xy(right)}L${xy(front)}Z`;
  return (
    <svg aria-hidden="true" className="city-art city-night" height="1" width="1">
      <linearGradient id={id} x1="0" x2="0" y1="0" y2="1">
        <stop offset="0" stopColor="var(--city-sky-top)" />
        <stop offset="1" stopColor="var(--city-sky)" />
      </linearGradient>
      <path d={sky} fill={`url(#${id})`} />
      <g fill="var(--city-moon)">
        {STARS.map(star => {
          const { x, y } = at(star);
          return <circle cx={x} cy={y} fillOpacity="0.75" key={star.x} r={star.r} />;
        })}
        <path d={MOON} transform={`translate(${moon.x} ${moon.y})`} />
      </g>
      <path d={CLOUD} fill="var(--city-cloud)" transform={`translate(${cloud.x} ${cloud.y})`} />
    </svg>
  );
}
