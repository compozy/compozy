/** The dark screen of a robot, with eyes of light. */
import type { HeadMood } from "../contract";
import { Eye, Mouth } from "./draw";
import { GLOW } from "./screen-colors";

export interface ScreenFaceProps {
  mood: HeadMood;
  small: boolean;
  x?: number;
  y: number;
  gap?: number;
  size?: number;
  glow?: string;
  /** From the eyes to the mouth. Absent: no mouth. */
  drop?: number;
}

export function ScreenFace({
  mood,
  small,
  x = 60,
  y,
  gap = 30,
  size = 1,
  glow = GLOW,
  drop,
}: ScreenFaceProps) {
  const half = (small ? gap * 1.1 : gap) / 2;
  const eye = { glint: false, ink: glow, mood, size, small, y };
  return (
    <>
      <Eye {...eye} side={-1} x={x - half} />
      <Eye {...eye} side={1} x={x + half} />
      {drop !== undefined && !small ? (
        <Mouth ink={glow} mood={mood} width={6} x={x} y={y + drop} />
      ) : null}
    </>
  );
}
