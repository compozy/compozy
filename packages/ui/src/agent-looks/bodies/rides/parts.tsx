/** What the rides and the odd bodies share: poses, hands that ask, and the signs of a failure. */
import type { ReactNode } from "react";

import type { CharacterTones } from "../../contract";
import type { BodyPose } from "../contract";
import { Hand, Laptop, Limb, RaisedArm } from "../kit";
import { isDown, type Point } from "../pose";
import { fixed, GLOVE, INK, line, STEEL } from "../ink";
import { GLASS_OFF, GLASS } from "./colors";
import { type Place, FOOT } from "./poses";

const PUFF = fixed("#b9b4bd");
const RUBBER = fixed("#565d70");

export function Placed({ place, children }: { place: Place; children: ReactNode }) {
  return (
    <g transform={`translate(0 ${place.y ?? 0}) rotate(${place.turn ?? 0} ${FOOT.x} ${FOOT.y})`}>
      {children}
    </g>
  );
}

export interface ArmProps {
  pose: BodyPose;
  /** The shoulder. */
  from: Point;
  /** The open hand, beside the eyes or higher. Without a place, the body asks in another way. */
  ask?: Point;
  done?: Point;
  tones?: CharacterTones;
  hand?: CharacterTones;
  width?: number;
}

/** The arm that comes out only for `ask` and `done`. */
export function Arm({ pose, from, ask, done, tones = STEEL, hand = GLOVE, width = 11 }: ArmProps) {
  const to = pose === "ask" ? ask : done;
  if (!to) return null;
  return <RaisedArm from={from} hand={hand} pose={pose} sleeve={tones} to={to} width={width} />;
}

/** Turns a drawing to the other side of the point `x`. */
export function Mirror({ x = 120, children }: { x?: number; children: ReactNode }) {
  return <g transform={`matrix(-1 0 0 1 ${x * 2} 0)`}>{children}</g>;
}

/** The laptop and the two hands that type. */
export function Desk({
  at,
  shoulders,
  tones = STEEL,
  hand = GLOVE,
}: {
  at: Point;
  /** Where the arms start: how far from the middle, and the height. */
  shoulders?: Point;
  tones?: CharacterTones;
  hand?: CharacterTones;
}) {
  const reach = 35;
  return (
    <>
      {shoulders ? (
        <>
          <Limb
            d={`M${at.x - shoulders.x} ${shoulders.y}Q${at.x - shoulders.x - 8} ${at.y} ${at.x - reach} ${at.y + 5}`}
            tones={tones}
            width={9}
          />
          <Limb
            d={`M${at.x + shoulders.x} ${shoulders.y}Q${at.x + shoulders.x + 8} ${at.y} ${at.x + reach} ${at.y + 5}`}
            tones={tones}
            width={9}
          />
        </>
      ) : null}
      <Laptop x={at.x} y={at.y} />
      <Hand r={9} tones={hand} x={at.x - reach} y={at.y + 5} />
      <Hand r={9} tones={hand} x={at.x + reach} y={at.y + 5} />
    </>
  );
}

/** Smoke of a machine that failed. The outline is clear on light and dark ground. */
export function Smoke({ x, y }: Point) {
  return (
    <g
      fill={PUFF.base}
      stroke={INK}
      strokeLinejoin="round"
      strokeWidth={4.5}
      transform={`translate(${x} ${y}) scale(1.25)`}
    >
      <circle cx={-3} cy={-38} r={7} />
      <circle cx={5} cy={-21} r={10} />
      <path d="M-14 6a9 9 0 0 1 2-16a11 11 0 0 1 20 1a9 9 0 0 1 4 15q-13 6-26 0z" />
    </g>
  );
}

/** A crack in a filled part. */
export function Crack({ d }: { d: string }) {
  return <path d={d} {...line} strokeWidth={4} />;
}

/** Two strips on a crack. */
export function Plaster({ x, y, turn = 0 }: Point & { turn?: number }) {
  return (
    <g transform={`translate(${x} ${y}) rotate(${turn})`}>
      {[45, -45].map(angle => (
        <rect
          fill="#ffe6c4"
          height={8}
          key={angle}
          rx={4}
          stroke={INK}
          strokeWidth={3}
          transform={`rotate(${angle})`}
          width={26}
          x={-13}
          y={-4}
        />
      ))}
    </g>
  );
}

/** A light of a machine. It is off when the machine sleeps, and broken when it failed. */
export function Light({ x, y, pose, r = 7 }: Point & { pose: BodyPose; r?: number }) {
  return (
    <circle
      cx={x}
      cy={y}
      fill={isDown(pose) ? GLASS_OFF : GLASS}
      r={r}
      stroke={INK}
      strokeWidth={4}
    />
  );
}

export function Wheel({ x, y, r, hub = STEEL.base }: Point & { r: number; hub?: string }) {
  return (
    <>
      <circle cx={x} cy={y} fill={RUBBER.base} r={r} stroke={INK} strokeWidth={5} />
      <circle cx={x} cy={y} fill={hub} r={r * 0.42} stroke={INK} strokeWidth={3.5} />
    </>
  );
}
