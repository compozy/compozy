/** Eyes with a white part, for monsters. */
import { useId } from "react";
import type { CharacterTones, HeadMood } from "../contract";
import { CREAM, FACE_INK, fold, lineOf } from "./strokes";

export interface BigEyeProps {
  x: number;
  y: number;
  r: number;
  mood: HeadMood;
  small: boolean;
  tones: CharacterTones;
  /** The color of the skin around the eye. */
  lid: string;
  side?: number;
}

/** A round eye: open, half closed, wide, squeezed or closed. */
export function BigEye({ x, y, r, mood, small, tones, lid, side = -1 }: BigEyeProps) {
  const id = useId();
  const ring = { stroke: tones.ink, strokeWidth: lineOf(small) * (r < 18 ? 0.8 : 0.9) };
  if (mood === "asleep") {
    return (
      <>
        <circle cx={x} cy={y} fill={lid} r={r} {...ring} />
        <path
          d={`M${x - r * 0.62} ${y + r * 0.02}q${r * 0.62} ${r * 0.62} ${r * 1.24} 0`}
          {...fold(small)}
        />
      </>
    );
  }
  if (mood === "problem") {
    const w = r * 0.36 * (side < 0 ? 1 : -1);
    const h = r * 0.4;
    return (
      <>
        <circle cx={x} cy={y} fill={CREAM} r={r} {...ring} />
        {side === 0 ? (
          <path
            d={`M${x - h} ${y - h}l${h * 2} ${h * 2}m0 ${-h * 2}l${-h * 2} ${h * 2}`}
            {...fold(small)}
          />
        ) : (
          <path d={`M${x - w} ${y - h}L${x + w} ${y}L${x - w} ${y + h}`} {...fold(small)} />
        )}
      </>
    );
  }
  const pupil = r * (mood === "asks" ? 0.36 : 0.48);
  const down = mood === "working" ? r * 0.34 : mood === "asks" ? -r * 0.16 : 0;
  return (
    <>
      <circle cx={x} cy={y} fill={CREAM} r={r} />
      <circle cx={x} cy={y + down} fill={FACE_INK} r={pupil} />
      {small ? null : (
        <circle cx={x + pupil * 0.36} cy={y + down - pupil * 0.36} fill="#fff" r={pupil * 0.3} />
      )}
      {mood === "working" ? (
        <>
          <clipPath id={id}>
            <circle cx={x} cy={y} r={r} />
          </clipPath>
          <path
            clipPath={`url(#${id})`}
            d={`M${x - r} ${y - r}h${r * 2}v${r * 0.88}q${-r} ${-r * 0.6} ${-r * 2} 0z`}
            fill={lid}
            stroke={FACE_INK}
            strokeWidth={small ? 5 : 3.5}
          />
        </>
      ) : null}
      <circle cx={x} cy={y} fill="none" r={r} {...ring} />
    </>
  );
}
