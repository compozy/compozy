/** The colors and the lines that all drawings share. */
import type { CharacterTones } from "../contract";
import type { SVGProps } from "react";

/** Eyes and mouths. They stay dark when the outline is lighter. */
export const FACE_INK = "#26171d";
export const CREAM = "#fff8ea";
export const HORN = "#f5deb0";
export const HORN_SHADE = "#dcb87c";

/** Fits each SVG shape, because it has no `ref` and no event of one element. */
type StrokeProps = Pick<
  SVGProps<SVGElement>,
  "fill" | "stroke" | "strokeLinecap" | "strokeLinejoin" | "strokeWidth"
>;

const LINE = { normal: 5, small: 8 };
const FOLD = { normal: 4, small: 7 };
export const lineOf = (small: boolean) => (small ? LINE.small : LINE.normal);

/** The outline of each part. */
export function outline(tones: CharacterTones, small: boolean): StrokeProps {
  return {
    stroke: tones.ink,
    strokeWidth: lineOf(small),
    strokeLinejoin: "round",
    strokeLinecap: "round",
  };
}

/** A line inside the drawing: a mouth, a brow or a fold. */
export function fold(small: boolean, ink: string = FACE_INK): StrokeProps {
  return {
    ...outline({ ink } as CharacterTones, small),
    fill: "none",
    strokeWidth: small ? FOLD.small : FOLD.normal,
  };
}
