import type { CharacterDrawingProps } from "../../contract";
import { Part, Shine } from "../draw";
import { outline } from "../strokes";
import { STEEL, STEEL_DARK } from "../metal";
import { ScreenFace } from "../screen";
import { SCREEN } from "../screen-colors";

/** Two arms and a round base. The face is in the base. */
const BODY = "M9 40H41V50Q41 57 48 57H72Q79 57 79 50V40H111V64C111 94 90 113 60 113S9 94 9 64Z";
const LEFT_TIP = "M15 9H35Q41 9 41 15V40H9V15Q9 9 15 9Z";
const RIGHT_TIP = "M85 9H105Q111 9 111 15V40H79V15Q79 9 85 9Z";

/** A magnet that points up. */
export function Magnet({ tones, mood, small }: CharacterDrawingProps) {
  const tip = { fill: STEEL, shade: STEEL_DARK, small, tones };
  return (
    <>
      <Part d={LEFT_TIP} {...tip} />
      <Part d={RIGHT_TIP} {...tip} />
      <Part d={BODY} fill={tones.base} shade={tones.dark} small={small} tones={tones} />
      <rect
        fill={SCREEN}
        height={small ? 34 : 33}
        rx={small ? 16 : 15}
        width={small ? 72 : 66}
        x={small ? 24 : 27}
        y={small ? 66 : 67}
        {...outline(tones, small)}
        strokeWidth={small ? 5 : 4.5}
      />
      <ScreenFace drop={11} gap={30} mood={mood} size={0.88} small={small} y={small ? 83 : 80} />
      <Shine rx={7} ry={3.6} small={small} turn={-75} x={20} y={56} />
    </>
  );
}
