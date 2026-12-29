import type { CharacterDrawingProps } from "../../contract";
import { BigEye } from "../big-eye";
import { Mouth, Part, Shine } from "../draw";
import { CREAM, fold } from "../strokes";

const TALL = "M41 6C62 6 73 21 74 42L78 112H20Q9 112 9 101V42C9 21 21 6 41 6Z";
const SHORT =
  "M83 47C101 47 111 60 111 78V101Q111 112 100 112H52C54 101 55 90 55 78C55 60 65 47 83 47Z";

/** Two heads that share one body: a tall one, and a short one in front of it. */
export function Duo({ tones, mood, small }: CharacterDrawingProps) {
  const eye = { mood, side: 0, small, tones };
  return (
    <>
      <Part d={TALL} fill={tones.base} shade={tones.dark} small={small} tones={tones} />
      <Part d={SHORT} fill={tones.light} shade={tones.base} small={small} tones={tones} />
      <BigEye {...eye} lid={tones.base} r={small ? 20 : 18} x={40} y={small ? 37 : 38} />
      <BigEye {...eye} lid={tones.light} r={small ? 17 : 14.5} x={83} y={small ? 77 : 74} />
      {small ? null : (
        <>
          <Mouth mood={mood} width={8} x={36} y={70} />
          <Mouth mood={mood} width={6} x={83} y={97} />
          <path d="M20 92H32M20 101H28" {...fold(false, tones.dark)} />
        </>
      )}
      {small || mood !== "awake" ? null : <path d="M38 75.5h6.5v5q-3.2 3-6.5 0z" fill={CREAM} />}
      <Shine small={small} x={24} y={20} />
    </>
  );
}
