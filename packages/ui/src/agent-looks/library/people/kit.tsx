/** What People and Animals add to the drawing kit: paths of curls and spines, and the head of a person. */
import type { ReactNode } from "react";
import type { CharacterDefinition, CharacterDrawingProps } from "../../contract";
import { Face, Part } from "../draw";
import { FACE_INK, fold } from "../strokes";
import { oval } from "./paths";
import type { Skin } from "./skin";

/** The scale that keeps the outline of the widest hats and ears inside the box. */
const INSET = { full: 0.95, small: 0.97 };

/** A drawing with its margin, so all characters fill the same box. */
export function InsetDrawing({
  Drawing,
  ...props
}: CharacterDrawingProps & Pick<CharacterDefinition, "Drawing">) {
  const scale = props.small ? INSET.small : INSET.full;
  return (
    <g transform={`translate(60 60) scale(${scale}) translate(-60 -60)`}>
      <Drawing {...props} />
    </g>
  );
}

const FACE =
  "M60 24C86 24 101 42 101 66C101 92 84 111 60 111C36 111 19 92 19 66C19 42 34 24 60 24Z";
/** For a person with much hair at the sides. */
const NARROW_FACE =
  "M60 34C83 34 95 48 95 70C95 97 81 111 60 111C39 111 25 97 25 70C25 48 37 34 60 34Z";
const EAR = { y: 73, rx: 9, ry: 11 };

export interface HeadProps extends CharacterDrawingProps {
  skin: Skin;
  /** Height of the eyes. */
  y?: number;
  drop?: number;
  ears?: boolean;
  narrow?: boolean;
  /** The drawing adds the face itself, above glasses. */
  faceless?: boolean;
  cheeks?: boolean;
  mouth?: boolean;
  /** False when a hat or hair touches the raised brows. */
  brows?: boolean;
  /** Marks on the skin, below the outline: stubble, freckles or a beard shadow. */
  children?: ReactNode;
}

/** The skin, the ears and the face. Hair and hats go below and above it. */
export function Head({
  tones,
  small,
  mood,
  skin,
  y = 74,
  drop = 18,
  ears = true,
  narrow = false,
  faceless = false,
  cheeks = true,
  mouth = true,
  brows = true,
  children,
}: HeadProps) {
  const on = { tones, small };
  return (
    <>
      {ears ? (
        <>
          <Part {...on} d={oval(17, EAR.y, EAR.rx, EAR.ry)} fill={skin.base} shade={skin.base} />
          <Part {...on} d={oval(103, EAR.y, EAR.rx, EAR.ry)} fill={skin.base} shade={skin.shade} />
        </>
      ) : null}
      <Part {...on} d={narrow ? NARROW_FACE : FACE} fill={skin.base} shade={skin.shade}>
        {children}
        {cheeks && !small ? (
          <g fill={skin.cheek} opacity={0.55}>
            <ellipse cx={narrow ? 37 : 33} cy={y + 13} rx={7} ry={4.5} />
            <ellipse cx={narrow ? 83 : 87} cy={y + 13} rx={7} ry={4.5} />
          </g>
        ) : null}
      </Part>
      {faceless ? null : (
        <Face
          brows={brows}
          drop={drop}
          gap={narrow ? 29 : 32}
          ink={FACE_INK}
          mood={mood}
          mouth={mouth}
          small={small}
          y={y}
        />
      )}
    </>
  );
}

/** A soft line in hair, wool or cloth. A small drawing has none. */
export function Crease({
  small,
  d,
  color,
  width,
}: {
  small: boolean;
  d: string;
  color: string;
  width?: number;
}) {
  if (small) return null;
  return <path d={d} {...fold(false, color)} {...(width ? { strokeWidth: width } : {})} />;
}
