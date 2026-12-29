/**
 * The drawing kit of the library: outline, shade, eyes and mouths. The box is 120 x 120. All
 * families use the same values, so the characters look like one set.
 */
import { useId, type ReactNode } from "react";
import type { CharacterTones, HeadMood } from "../contract";
import { outline, FACE_INK, fold, CREAM } from "./strokes";

const TONGUE = "#f4808a";
/** The eye that asks, in a small head and on the screen of a robot. */
const WIDE = {
  small: { rx: 11, ry: 13, ring: 3.5, pupil: 5.5, lampPupil: 4.5 },
  normal: { rx: 8.5, ry: 11, ring: 3, pupil: 4.5, lampPupil: 3.6 },
};
/** The top edge of an eye that works. On a face, a flat line looks angry. */
const LID_CURVE = { soft: 0.85, flat: 0.42 };
const SHADE_MOVE = { x: -8, y: -6 };

export interface PartProps {
  d: string;
  fill: string;
  shade: string;
  tones: CharacterTones;
  small: boolean;
  /** How far the light part moves from the edge. */
  move?: { x: number; y: number };
  /** Drawn on the fill and below the outline, inside the shape. */
  children?: ReactNode;
}

/** A closed shape with flat color, one shade on the right and bottom edge, and the outline. */
export function Part({ d, fill, shade, tones, small, move = SHADE_MOVE, children }: PartProps) {
  const id = useId();
  if (small && !children) return <path d={d} fill={fill} {...outline(tones, small)} />;
  return (
    <>
      <clipPath id={id}>
        <path d={d} />
      </clipPath>
      <g clipPath={`url(#${id})`}>
        <path d={d} fill={small ? fill : shade} />
        {small ? null : <path d={d} fill={fill} transform={`translate(${move.x} ${move.y})`} />}
        {children}
      </g>
      <path d={d} fill="none" {...outline(tones, small)} />
    </>
  );
}

/** The one highlight. */
export function Shine({
  x,
  y,
  rx = 9,
  ry = 5,
  turn = -30,
  small,
}: {
  x: number;
  y: number;
  rx?: number;
  ry?: number;
  turn?: number;
  small: boolean;
}) {
  if (small) return null;
  return (
    <ellipse
      cx={x}
      cy={y}
      fill="#fff"
      opacity={0.4}
      rx={rx}
      ry={ry}
      transform={`rotate(${turn} ${x} ${y})`}
    />
  );
}

export interface EyeProps {
  x: number;
  y: number;
  mood: HeadMood;
  small: boolean;
  ink?: string;
  size?: number;
  glint?: boolean;
  /** -1 for the left eye, 1 for the right eye. `problem` needs it. */
  side?: number;
}

/** One eye of one mood, with its half width and its half height. */
interface EyeShape extends Required<Omit<EyeProps, "mood">> {
  rx: number;
  ry: number;
}

function AsleepEye({ x, y, rx, ry, small, ink }: EyeShape) {
  const w = rx * 1.25;
  return <path d={`M${x - w} ${y}q${w} ${ry * 0.95} ${w * 2} 0`} {...fold(small, ink)} />;
}

function ProblemEye({ x, y, rx, ry, small, ink, side }: EyeShape) {
  const line = fold(small, ink);
  const h = ry * 0.72;
  if (side === 0) {
    return (
      <path d={`M${x - h} ${y - h}l${h * 2} ${h * 2}m0 ${-h * 2}l${-h * 2} ${h * 2}`} {...line} />
    );
  }
  const w = rx * 0.95 * (side < 0 ? 1 : -1);
  return <path d={`M${x - w} ${y - h}L${x + w} ${y}L${x - w} ${y + h}`} {...line} />;
}

/** The eye looks down at the work: a soft lid across the upper part, and the light stays in it. */
function WorkingEye({ x, y, rx, ry, small, ink, size, glint }: EyeShape) {
  const lit = glint && !small;
  const top = y - ry * (small ? 0.12 : 0.05);
  const w = rx * (small ? 1.2 : 1.08);
  return (
    <>
      <path
        d={`M${x - w} ${top}Q${x} ${top - ry * (lit ? LID_CURVE.soft : LID_CURVE.flat)} ${x + w} ${top}A${w} ${ry} 0 0 1 ${x - w} ${top}Z`}
        fill={ink}
        stroke={ink}
        strokeLinejoin="round"
        strokeWidth={small ? 2 : 1.5}
      />
      {lit ? <circle cx={x + rx * 0.35} cy={y + ry * 0.1} fill="#fff" r={2.1 * size} /> : null}
    </>
  );
}

/** Wide eyes: they are clear at 16 px. A lamp eye (no glint) has its own light around the pupil. */
function WideEye({ x, y, small, ink, size, glint }: EyeShape) {
  const wide = small ? WIDE.small : WIDE.normal;
  return (
    <>
      <ellipse
        cx={x}
        cy={y}
        fill={glint ? CREAM : ink}
        rx={wide.rx * size}
        ry={wide.ry * size}
        stroke={glint ? ink : "none"}
        strokeWidth={wide.ring}
      />
      <circle cx={x} cy={y} fill={FACE_INK} r={(glint ? wide.pupil : wide.lampPupil) * size} />
    </>
  );
}

function OpenEye({ x, y, rx, ry, small, ink, size, glint, grow }: EyeShape & { grow: number }) {
  return (
    <>
      <ellipse cx={x} cy={y} fill={ink} rx={rx * grow} ry={ry * grow} />
      {small || !glint ? null : (
        <circle cx={x + rx * 0.35} cy={y - ry * 0.4} fill="#fff" r={2.3 * size * grow} />
      )}
    </>
  );
}

/** One eye without white, by mood. `size` 1 is the size of the kit. */
export function Eye({
  mood,
  small,
  ink = FACE_INK,
  size = 1,
  glint = true,
  side = 0,
  ...at
}: EyeProps) {
  const eye: EyeShape = {
    ...at,
    small,
    ink,
    size,
    glint,
    side,
    rx: (small ? 8 : 6) * size,
    ry: (small ? 11 : 8.5) * size,
  };
  switch (mood) {
    case "asleep":
      return <AsleepEye {...eye} />;
    case "problem":
      return <ProblemEye {...eye} />;
    case "working":
      return <WorkingEye {...eye} />;
    case "asks":
      return small || !glint ? <WideEye {...eye} /> : <OpenEye {...eye} grow={1.2} />;
    default:
      return <OpenEye {...eye} grow={1} />;
  }
}

export interface FaceProps {
  mood: HeadMood;
  small: boolean;
  ink?: string;
  /** Middle of the face, and the height of the eyes. */
  x?: number;
  y: number;
  /** Distance between the eyes. */
  gap?: number;
  size?: number;
  /** From the eyes to the mouth. */
  drop?: number;
  mouth?: boolean;
  /** The raised brows of `asks`. Set it to false when the forehead has no space. */
  brows?: boolean;
}

/** Two eyes and a mouth. A small drawing has no mouth. */
export function Face({
  mood,
  small,
  ink,
  x = 60,
  y,
  gap = 32,
  size = 1,
  drop = 19,
  mouth = true,
  brows = true,
}: FaceProps) {
  const half = (small ? gap * 1.18 : gap) / 2;
  return (
    <>
      <Eye ink={ink} mood={mood} side={-1} size={size} small={small} x={x - half} y={y} />
      <Eye ink={ink} mood={mood} side={1} size={size} small={small} x={x + half} y={y} />
      {brows && mood === "asks" && !small ? (
        <Brows gap={half} ink={ink} x={x} y={y - 17 * size} />
      ) : null}
      {mouth && !small ? <Mouth ink={ink} mood={mood} x={x} y={y + drop} /> : null}
    </>
  );
}

export function Brows({ x, y, gap, ink }: { x: number; y: number; gap: number; ink?: string }) {
  return (
    <path
      d={`M${x - gap - 6} ${y + 1}q5-5 11-2M${x + gap - 5} ${y - 1}q6-3 11 2`}
      {...fold(false, ink)}
    />
  );
}

export function Mouth({
  mood,
  x,
  y,
  ink = FACE_INK,
  width = 7,
}: {
  mood: HeadMood;
  x: number;
  y: number;
  ink?: string;
  width?: number;
}) {
  if (mood === "asks")
    return <ellipse cx={x} cy={y + 2} fill={ink} rx={width * 0.62} ry={width * 0.75} />;
  if (mood === "working") {
    // A small smile with the tip of the tongue: a person who does careful work.
    const w = width * 0.85;
    return (
      <>
        <path
          d={`M${x - 1} ${y + 2}h${width * 0.95}v${width * 0.35}a${width * 0.475} ${width * 0.5} 0 0 1 ${-width * 0.95} 0z`}
          fill={TONGUE}
        />
        <path d={`M${x - w} ${y}q${w} ${w * 0.7} ${w * 2} 0`} {...fold(false, ink)} />
      </>
    );
  }
  const curve = { awake: 0.95, problem: -0.9, asleep: 0.6 }[mood];
  const w = mood === "asleep" ? width * 0.6 : width;
  const from = mood === "problem" ? y + 4 : y;
  return <path d={`M${x - w} ${from}q${w} ${w * curve} ${w * 2} 0`} {...fold(false, ink)} />;
}
