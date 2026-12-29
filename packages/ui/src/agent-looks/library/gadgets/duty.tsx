/** Objects on duty: a siren and a rocket. */
import type { CharacterDrawingProps } from "../../contract";
import { Face, Part, Shine } from "../draw";
import { outline } from "../strokes";
import { STEEL, STEEL_DARK } from "../metal";
import { ScreenFace } from "../screen";
import { SCREEN } from "../screen-colors";

const BAND = "#f6c945";
const STRIPES = [4, 28, 52, 76, 100].map(x => `M${x} 112l12-20h11l-12 20z`).join("");
const LAMP = "#ee5a4f";
const LAMP_DARK = "#c23b3a";

export function Siren({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  return (
    <>
      {small ? null : <path d="M22 26L14 20M98 26L106 20" {...line} fill="none" />}
      <Part
        d="M34 48V32C34 16 44 8 60 8S86 16 86 32V48Z"
        fill={LAMP}
        shade={LAMP_DARK}
        small={small}
        tones={tones}
      />
      <Shine small={small} x={47} y={22} />
      <Part
        d="M24 43H96Q113 43 113 58V96Q113 109 100 109H20Q7 109 7 96V58Q7 43 24 43Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      >
        {small ? null : (
          <>
            <path d="M0 92H120V112H0Z" fill={BAND} />
            <path d={STRIPES} fill={tones.ink} />
          </>
        )}
      </Part>
      {small ? null : <path d="M8 92H112" {...line} fill="none" strokeWidth={4} />}
      <Face
        brows={false}
        drop={16}
        gap={42}
        mood={mood}
        size={1.05}
        small={small}
        y={small ? 74 : 65}
      />
    </>
  );
}

export function Rocket({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  const fin = { fill: LAMP, shade: LAMP_DARK, small, tones };
  return (
    <>
      <path d="M44 98H76V106Q76 112 70 112H50Q44 112 44 106Z" fill={STEEL_DARK} {...line} />
      <Part d="M30 62C14 70 6 84 8 106C18 100 26 98 36 98Z" {...fin} />
      <Part d="M90 62C106 70 114 84 112 106C102 100 94 98 84 98Z" {...fin} />
      <Part
        d="M60 6C86 18 100 40 100 67C100 82 95 94 88 102H32C25 94 20 82 20 67C20 40 34 18 60 6Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      >
        <path d="M20 0H100V30H20Z" fill={LAMP} />
      </Part>
      {small ? null : <path d="M42 30H78" {...line} strokeWidth={4} />}
      <circle cx={60} cy={63} fill={SCREEN} r={27} {...line} strokeWidth={5} />
      {small ? null : <circle cx={60} cy={63} fill="none" r={27} stroke={STEEL} strokeWidth={2} />}
      <ScreenFace
        drop={14}
        gap={22}
        mood={mood}
        size={small ? 0.8 : 0.9}
        small={small}
        y={small ? 63 : 60}
      />
    </>
  );
}
