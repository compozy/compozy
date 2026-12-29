/**
 * The parts that the bodies share: shapes, limbs, hands, the laptop, the collar that holds a head,
 * and the person. All points are in the body box of 240 x 240.
 */
import type { ReactNode } from "react";

import type { CharacterTones } from "../contract";
import { Part } from "../library/draw";
import type { BodyDrawingProps, BodyPose } from "./contract";
import { onMap, line, LINE, GLOVE, INK, thin, DARK_STEEL, STEEL } from "./ink";
import { type Point, LAPTOP, isDown, DOWN } from "./pose";

const SHAPE_MOVE: Point = { x: -7, y: -4 };

export interface ShapeProps {
  d: string;
  tones: CharacterTones;
  /** How far the light part moves from the edge. */
  move?: Point;
  /** Drawn on the fill and below the outline, inside the shape. */
  children?: ReactNode;
}

export function Shape({ d, tones, move = SHAPE_MOVE, children }: ShapeProps) {
  return (
    <Part d={d} fill={tones.base} move={move} shade={tones.dark} small={false} tones={onMap(tones)}>
      {children}
    </Part>
  );
}

const LIMB = 17;

/** An arm, a leg or a hose: one thick line with an outline. */
export function Limb({
  d,
  tones,
  width = LIMB,
}: {
  d: string;
  tones: CharacterTones;
  width?: number;
}) {
  return (
    <>
      <path d={d} {...line} strokeWidth={width + LINE * 2} />
      <path d={d} {...line} stroke={tones.base} strokeWidth={width} />
    </>
  );
}

const HAND = 10.5;

interface HandProps extends Point {
  tones?: CharacterTones;
}

/** A closed hand. */
export function Hand({ x, y, tones = GLOVE, r = HAND }: HandProps & { r?: number }) {
  return <circle cx={x} cy={y} fill={tones.base} r={r} stroke={INK} strokeWidth={LINE} />;
}

const FINGERS = "M-6-4L-13-18M-1-6L-3-23M5-5L8-21M7 2L19-7";
const FINGER = 7.5;

/** The open hand of `ask`. `x` and `y` are the middle of the palm. */
export function OpenHand({ x, y, tones = GLOVE, turn = 0 }: HandProps & { turn?: number }) {
  return (
    <g transform={`translate(${x} ${y}) rotate(${turn})`}>
      <path d={FINGERS} {...line} strokeWidth={FINGER + LINE * 2} />
      <circle fill={tones.base} r={12} stroke={INK} strokeWidth={LINE} />
      <path d={FINGERS} {...line} stroke={tones.base} strokeWidth={FINGER} />
      <circle fill={tones.base} r={9.5} />
    </g>
  );
}

/** The thumb of `done`. `x` and `y` are the middle of the fist. */
export function ThumbUp({ x, y, tones = GLOVE }: HandProps) {
  return (
    <g transform={`translate(${x} ${y})`}>
      <path d="M-7-4Q-7-16-2-26" {...line} strokeWidth={21} />
      <rect {...line} fill={tones.base} height={27} rx={10} width={31} x={-16} y={-12} />
      <path d="M-7-2Q-7-16-2-26" {...line} stroke={tones.base} strokeWidth={11} />
      <path d="M3-4H14M3 4H14" {...thin} strokeWidth={3} />
    </g>
  );
}

/** The hand of a wave leans to the outside. */
const WAVE_TURN = 12;
/** Where a hand goes. `ask` is at the height of the eyes, outside the widest head. */
const RAISED = { ask: { x: 208, y: 86 }, done: { x: 198, y: 150 } } as const;

export interface RaisedArmProps {
  pose: BodyPose;
  /** The shoulder. */
  from: Point;
  /** The hand. Without it, the place that is correct for a person. */
  to?: Point;
  sleeve: CharacterTones;
  hand?: CharacterTones;
  cuff?: CharacterTones;
  width?: number;
}

/**
 * The arm that waves in `ask` and shows the thumb in `done`. It draws nothing in the other poses.
 * Draw it in `Front`, so no head and no hood hides the hand.
 */
export function RaisedArm({
  pose,
  from,
  to,
  sleeve,
  hand = GLOVE,
  cuff,
  width = LIMB,
}: RaisedArmProps) {
  if (pose !== "ask" && pose !== "done") return null;
  const end = to ?? RAISED[pose];
  const asks = pose === "ask";
  const wrist = asks ? { x: end.x - 2, y: end.y + 20 } : { x: end.x - 3, y: end.y + 16 };
  const elbow = asks
    ? { x: end.x - 10, y: end.y + 58 }
    : { x: end.x - 16, y: Math.max(from.y + 18, end.y + 32) };
  const arm = `M${from.x} ${from.y}L${elbow.x} ${elbow.y}L${wrist.x} ${wrist.y}`;
  return (
    <>
      <Limb d={arm} tones={sleeve} width={width} />
      {cuff ? <Limb d={`M${wrist.x - 3} ${wrist.y}h6`} tones={cuff} width={width - 7} /> : null}
      {asks ? (
        <OpenHand tones={hand} turn={WAVE_TURN} x={end.x} y={end.y} />
      ) : (
        <ThumbUp tones={hand} x={end.x} y={end.y} />
      )}
    </>
  );
}

/** The back of an open laptop. `x` is the middle and `y` is near the hinge. */
export function Laptop({ x = LAPTOP.x, y = LAPTOP.y }: Partial<Point>) {
  return (
    <>
      <Shape d={`M${x - 31} ${y - 21}q0-6 6-6h50q6 0 6 6v31h-62z`} tones={DARK_STEEL} />
      <path d={`M${x - 38} ${y + 11}h76`} {...line} strokeWidth={11} />
      <path d={`M${x - 37} ${y + 11}h74`} {...line} stroke={STEEL.base} strokeWidth={4} />
    </>
  );
}

export interface CollarProps {
  tones: CharacterTones;
  /** The middle of the opening. */
  x?: number;
  y?: number;
  /** Half of the width. */
  half?: number;
}

/** A flat head, such as a tape, ends far above the chin. The neck goes up to it. */
const NECK = 20;
const COLLAR = { x: 120, y: 138, half: 36 };

/**
 * The back of the collar and the neck. It goes up behind the chin, so a head with a narrow or an
 * open bottom has no gap. Draw it in `Back`, after the torso.
 */
export function CollarBack({ tones, x = COLLAR.x, y = COLLAR.y, half = COLLAR.half }: CollarProps) {
  const neck = `M${x} ${y + 8}V${y - NECK}`;
  return (
    <>
      <path
        {...line}
        d={`M${x - half} ${y + 6}Q${x - half + 4} ${y - 16} ${x} ${y - 18}Q${x + half - 4} ${y - 16} ${x + half} ${y + 6}Q${x + half - 6} ${y + 20} ${x} ${y + 20}Q${x - half + 6} ${y + 20} ${x - half} ${y + 6}Z`}
        fill={tones.dark}
      />
      <path d={neck} {...line} strokeLinecap="butt" strokeWidth={34} />
      <path d={neck} {...line} stroke={tones.base} strokeLinecap="butt" strokeWidth={24} />
    </>
  );
}

/** The front of the collar. It covers the bottom of the chin. Draw it in `Front`. */
export function CollarFront({
  tones,
  x = COLLAR.x,
  y = COLLAR.y,
  half = COLLAR.half,
}: CollarProps) {
  return (
    <Shape
      d={`M${x - half} ${y + 2}Q${x - half * 0.6} ${y + 11} ${x} ${y + 11}Q${x + half * 0.6} ${y + 11} ${x + half} ${y + 2}Q${x + half + 5} ${y + 10} ${x + half} ${y + 15}Q${x + half * 0.6} ${y + 25} ${x} ${y + 25}Q${x - half * 0.6} ${y + 25} ${x - half} ${y + 15}Q${x - half - 5} ${y + 10} ${x - half} ${y + 2}Z`}
      move={{ x: -4, y: -4 }}
      tones={tones}
    />
  );
}

/** Moves the drawing of a torso or a collar with a person that sits. */
export function Seated({ pose, children }: { pose: BodyPose; children: ReactNode }) {
  return <g transform={isDown(pose) ? `translate(0 ${DOWN})` : undefined}>{children}</g>;
}

export interface PersonLook {
  sleeve: CharacterTones;
  hand?: CharacterTones;
  cuff?: CharacterTones;
  leg: CharacterTones;
  shoe: CharacterTones;
  /** The thickness of the arms. */
  arm?: number;
}

export interface PersonProps extends BodyDrawingProps, PersonLook {
  /** The torso. It is drawn for a standing person and moves down when the person sits. */
  children: ReactNode;
  /** Drawn behind everything: a cape, a tank, a bag. */
  behind?: ReactNode;
}

interface ArmLine {
  d: string;
  /** The wrist, for the cuff. */
  wrist: string;
  hand: Point;
}

/** The left arm. The right arm is its mirror. */
const ARM: Readonly<Record<"hang" | "type" | "hip" | "loose", ArmLine>> = {
  hang: { d: "M94 160Q75 168 73 186", wrist: "M70 186h6", hand: { x: 72, y: 196 } },
  type: { d: "M94 160Q68 174 78 190", wrist: "M76 190h5", hand: { x: 84, y: 198 } },
  hip: { d: "M94 160L60 174L78 189", wrist: "M75 186l5 5", hand: { x: 87, y: 194 } },
  loose: { d: "M94 162Q70 176 64 194", wrist: "M61 193l6 2", hand: { x: 61, y: 203 } },
};

const ARMS_OF: Readonly<
  Record<BodyPose, { left: keyof typeof ARM | null; right: keyof typeof ARM | null }>
> = {
  wait: { left: "hang", right: "hang" },
  work: { left: "type", right: "type" },
  ask: { left: "hang", right: null },
  done: { left: "hip", right: null },
  sleep: { left: "loose", right: "loose" },
  failed: { left: null, right: null },
};

const MIRROR = "matrix(-1 0 0 1 240 0)";

function Arm({ name, sleeve, cuff, arm = LIMB }: PersonLook & { name: keyof typeof ARM }) {
  return (
    <>
      <Limb d={ARM[name].d} tones={sleeve} width={arm} />
      {cuff ? <Limb d={ARM[name].wrist} tones={cuff} width={arm - 7} /> : null}
    </>
  );
}

function Legs({ pose, leg, shoe }: { pose: BodyPose; leg: CharacterTones; shoe: CharacterTones }) {
  if (pose === "sleep") {
    // Crossed legs: a small and closed shape.
    return (
      <>
        <Limb d="M98 212Q112 222 138 218" tones={leg} />
        <Limb d="M142 212Q128 222 102 218" tones={leg} />
        <Shape d="M132 214q2-9 14-8q14 2 13 12q-2 8-14 7q-14-1-13-11z" tones={shoe} />
        <Shape d="M108 214q-2-9-14-8q-14 2-13 12q2 8 14 7q14-1 13-11z" tones={shoe} />
      </>
    );
  }
  if (pose === "failed") {
    // The legs go to the front and the person sees the soles.
    return (
      <>
        <Limb d="M106 208L84 214" tones={leg} />
        <Limb d="M134 208L156 214" tones={leg} />
        <Shape d="M58 212q0-17 15-17t15 17t-15 16t-15-16z" tones={shoe} />
        <Shape d="M152 212q0-17 15-17t15 17t-15 16t-15-16z" tones={shoe} />
      </>
    );
  }
  return (
    <>
      <Limb d="M105 196V212" tones={leg} />
      <Limb d="M135 196V212" tones={leg} />
      <Shape d="M82 226q-3-18 16-18q16 0 17 18z" tones={shoe} />
      <Shape d="M158 226q3-18-16-18q-16 0-17 18z" tones={shoe} />
    </>
  );
}

/** Two legs, two arms and the torso in each pose. `PersonFront` has the parts before the head. */
export function Person({ pose, children, behind, leg, shoe, hand = GLOVE, ...look }: PersonProps) {
  const { left, right } = ARMS_OF[pose];
  const limbs = { ...look, leg, shoe };
  const down = isDown(pose);
  return (
    <>
      <Seated pose={pose}>{behind}</Seated>
      {down ? null : <Legs leg={leg} pose={pose} shoe={shoe} />}
      <Seated pose={pose}>
        {left && left !== "hip" ? <Arm {...limbs} name={left} /> : null}
        {right ? (
          <g transform={MIRROR}>
            <Arm {...limbs} name={right} />
          </g>
        ) : null}
        {children}
        {left === "hip" ? <Arm {...limbs} name={left} /> : null}
      </Seated>
      {down ? <Legs leg={leg} pose={pose} shoe={shoe} /> : null}
      {pose === "work" ? <Laptop /> : null}
      <Seated pose={pose}>
        {left ? <Hand tones={hand} {...ARM[left].hand} /> : null}
        {right ? <Hand tones={hand} x={240 - ARM[right].hand.x} y={ARM[right].hand.y} /> : null}
      </Seated>
    </>
  );
}

const SHOULDER: Point = { x: 150, y: 164 };

/** The arms that are in front of the head: the hand of `ask` and `done`, and the hands on the head. */
export function PersonFront({
  pose,
  sleeve,
  hand = GLOVE,
  cuff,
  arm = LIMB,
}: Omit<PersonLook, "leg" | "shoe"> & { pose: BodyPose }) {
  if (pose !== "failed")
    return (
      <RaisedArm cuff={cuff} from={SHOULDER} hand={hand} pose={pose} sleeve={sleeve} width={arm} />
    );
  const half = (
    <>
      <Limb d="M92 164L52 146L62 106" tones={sleeve} width={arm} />
      {cuff ? <Limb d="M59 107l6 1" tones={cuff} width={arm - 7} /> : null}
      <Hand r={12} tones={hand} x={68} y={92} />
      <path d="M72 85l6 3M72 93l7 1" {...thin} strokeWidth={3} />
    </>
  );
  return (
    <Seated pose={pose}>
      {half}
      <g transform={MIRROR}>{half}</g>
    </Seated>
  );
}
