/** Parts that more than one animal has: noses, muzzles and mirrored pairs. */
import { FACE_INK } from "../strokes";

export function Nose({ y, w = 8, h = 6 }: { y: number; w?: number; h?: number }) {
  return (
    <path
      d={`M${60 - w} ${y}q0 ${-h * 0.6} ${w} ${-h * 0.6}q${w} 0 ${w} ${h * 0.6}q-1 ${h} ${-w} ${h}q${-w + 1} 0 ${-w} ${-h}Z`}
      fill={FACE_INK}
    />
  );
}
