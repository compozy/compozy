/** A gear with a face. */
import type { CharacterDrawingProps } from "../../contract";
import { Face, Part } from "../draw";
import { outline } from "../strokes";

const COG = { teeth: 8, out: 53, in: 41, middle: 60 };

/** A gear with round teeth. */
function cogPath(): string {
  const step = (Math.PI * 2) / COG.teeth;
  const at = (radius: number, angle: number) =>
    `${(COG.middle + radius * Math.sin(angle)).toFixed(1)} ${(COG.middle - radius * Math.cos(angle)).toFixed(1)}`;
  const teeth = Array.from({ length: COG.teeth }, (_, index) => {
    const turn = index * step;
    return [
      `${at(COG.in, turn - step * 0.3)}`,
      `${at(COG.out, turn - step * 0.2)}`,
      `${at(COG.out, turn + step * 0.2)}`,
      `${at(COG.in, turn + step * 0.3)}`,
    ].join("L");
  });
  return `M${teeth.join("L")}Z`;
}
const COG_PATH = cogPath();

export function Cog({ tones, mood, small }: CharacterDrawingProps) {
  return (
    <>
      <Part d={COG_PATH} fill={tones.base} shade={tones.dark} small={small} tones={tones} />
      {small ? null : (
        <circle
          cx={60}
          cy={60}
          fill={tones.light}
          r={32}
          {...outline(tones, small)}
          strokeWidth={3.5}
        />
      )}
      <Face brows={false} mood={mood} size={small ? 1 : 1.05} small={small} y={small ? 60 : 55} />
    </>
  );
}
