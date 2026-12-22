import type { TransformsStyle } from "react-native";

type Transform = Exclude<TransformsStyle["transform"], string | undefined>;

/**
 * The welcome scene in its design space: 440 units wide, with the horizon at y 318. A point of the
 * scene has a width `x` and a depth `z` in world units. The shader of the wave and the faces on it
 * use the same `wave`, so an agent never leaves the surface.
 */
export const DESIGN_WIDTH = 440;
export const HORIZON = 318;
export const FOCAL = 430;
export const CAMERA = 1.02;
export const AMPLITUDE = 0.62;

/** The scene of a phone that shows it at rest: a still frame, and the start of a return. */
export const STILL_MS = 8000;
/** The entrance ends before this time. After it, the wave needs only half of the frames. */
export const ENTRANCE_MS = 1750;

const RISE = { delay: 250, duration: 1500 };
const SYMBOL_RISE = { delay: 250, duration: 950 };
const REVEAL_MS = 600;
const REVEAL_RISE = 18;

/** Size of the symbol in points. The native splash draws it at the same size (`app.config.ts`). */
export const SYMBOL_SIZE = 132;
/** Centre of the symbol at rest, in design units from the top. */
const SYMBOL_REST = 196;
const SYMBOL_FLOAT = 4;
/** The symbol keeps its full size down to this scale of the scene. Below it, both shrink. */
const SYMBOL_FULL_SCALE = 0.82;

const FACE_SIZE = 0.4;
const POP_MS = 520;
const HOP = { delay: 2600, stagger: 1080, every: 6480, duration: 460 };
/** An agent looks happy above this part of a hop. */
export const HAPPY_HOP = 0.12;

export interface Rider {
  /** The name that draws the face. */
  seed: string;
  x: number;
  z: number;
  /** Start of its entrance in ms. */
  delay: number;
  /** Its place in the order of the hops. */
  turn: number;
  /** The colored light on the wave below it. */
  light: string;
}

/** The agents on the wave, from the back to the front. The colors belong to the art. */
export const RIDERS: readonly Rider[] = [
  { seed: "checker", x: 1.95, z: 4.9, delay: 1140, turn: 2, light: "#fbd13d" },
  { seed: "reviewer", x: -0.42, z: 4.6, delay: 1340, turn: 5, light: "#f48374" },
  { seed: "sky", x: -1.35, z: 3.55, delay: 1260, turn: 4, light: "#5cf5b0" },
  { seed: "worker", x: 0.02, z: 3, delay: 960, turn: 3, light: "#b094f7" },
  { seed: "milo", x: 0.54, z: 2.35, delay: 1020, turn: 1, light: "#ffb3d9" },
  { seed: "maestro", x: -0.56, z: 2.1, delay: 900, turn: 0, light: "#00c2d1" },
];

/** Where the design space lies on the screen, in points. */
export interface SceneFrame {
  width: number;
  height: number;
  /** Points for one design unit. */
  scale: number;
  /** The y of design y 0. */
  top: number;
}

/** Size of a face in points. */
export function faceSize(rider: Rider, frame: SceneFrame): number {
  return ((FACE_SIZE * FOCAL) / rider.z) * frame.scale;
}

/** An agent far away gets less light. */
export function faceBrightness(rider: Rider): number {
  return 1 - 0.07 * Math.max(0, rider.z - 2.4);
}

export function easeOut(value: number): number {
  "worklet";
  return 1 - Math.pow(1 - Math.min(1, Math.max(0, value)), 3);
}

/** Passes its end a little, and comes back. */
function easeBack(value: number): number {
  "worklet";
  const x = Math.min(1, Math.max(0, value)) - 1;
  return 1 + 2.7 * x * x * x + 1.7 * x * x;
}

/** The time in the wave. */
export function waveTime(ms: number): number {
  "worklet";
  return ms / 1000 + 3;
}

/** Height of the wave at one point, from about -1 to 1. `wave-shader.ts` holds the same formula. */
export function wave(x: number, z: number, t: number): number {
  "worklet";
  return (
    0.5 * Math.sin(x * 0.95 + t * 0.42 + z * 0.55) +
    0.32 * Math.sin(x * 1.9 - t * 0.31 + z * 0.9) +
    0.18 * Math.sin(z * 1.7 + t * 0.55 - x * 0.6)
  );
}

/** The part of its full height that the wave has during the entrance. */
export function waveRise(ms: number): number {
  "worklet";
  return easeOut((ms - RISE.delay) / RISE.duration);
}

function hopAt(ms: number, turn: number): number {
  "worklet";
  const since = ms - HOP.delay - turn * HOP.stagger;
  if (since <= 0) return 0;
  const phase = since % HOP.every;
  return phase < HOP.duration ? Math.sin((phase / HOP.duration) * Math.PI) : 0;
}

export interface RiderPose {
  opacity: number;
  /** Height of the hop, from 0 to 1. */
  hop: number;
  transform: Transform;
}

/** The place of an agent on the wave. Its transform turns and grows from the bottom centre. */
export function riderPose(rider: Rider, frame: SceneFrame, ms: number): RiderPose {
  "worklet";
  const { x, z, delay, turn } = rider;
  const t = waveTime(ms);
  const unit = (FOCAL / z) * frame.scale;
  const size = FACE_SIZE * unit;
  const hop = hopAt(ms, turn);
  const pop = easeBack((ms - delay) / POP_MS);
  const ground =
    frame.top + HORIZON * frame.scale + (CAMERA - wave(x, z, t) * waveRise(ms) * AMPLITUDE) * unit;
  const slope = ((wave(x + 0.05, z, t) - wave(x - 0.05, z, t)) / 0.1) * AMPLITUDE;
  return {
    opacity: Math.min(1, Math.max(0, pop * 2)),
    hop,
    transform: [
      { translateX: frame.width / 2 + x * unit - size / 2 },
      { translateY: ground - size + 4 * frame.scale - hop * unit * 0.16 },
      { rotate: `${-Math.atan(slope) * 0.55}rad` },
      { scale: pop },
    ],
  };
}

/** The symbol goes from the centre of the screen, where the native splash draws it, to its place. */
export function symbolPose(
  frame: SceneFrame,
  screenHeight: number,
  ms: number
): { y: number; scale: number } {
  "worklet";
  const up = easeOut((ms - SYMBOL_RISE.delay) / SYMBOL_RISE.duration);
  const start = screenHeight / 2;
  const rest = frame.top + SYMBOL_REST * frame.scale;
  const float = Math.sin((ms / 1000) * 0.8) * SYMBOL_FLOAT * frame.scale * up;
  const size = Math.min(1, frame.scale / SYMBOL_FULL_SCALE);
  return { y: start + (rest - start) * up + float, scale: 1 + (size - 1) * up };
}

/** The entrance of a text or a control: it fades in and rises. */
export function revealPose(ms: number, delay: number): { opacity: number; transform: Transform } {
  "worklet";
  const shown = easeOut((ms - delay) / REVEAL_MS);
  return { opacity: shown, transform: [{ translateY: (1 - shown) * REVEAL_RISE }] };
}
