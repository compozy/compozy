/** A box head, a knight and a nut. */
import type { CharacterDrawingProps } from "../../contract";
import { BigEye } from "../big-eye";
import { Mouth, Part, Shine } from "../draw";
import { fold, outline } from "../strokes";
import { PLATE, STEEL_DARK } from "../metal";
import { ScreenFace } from "../screen";
import { SCREEN } from "../screen-colors";

const PLUME = "#f6c945";
const PLUME_DARK = "#d99a2b";
const TEETH = [48, 60, 72];

export function Bolt({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  const eye = { mood, small, tones, lid: tones.base, r: small ? 17 : 15, y: small ? 58 : 54 };
  return (
    <>
      <rect fill={STEEL_DARK} height={26} rx={5} width={16} x={6} y={44} {...line} />
      <rect fill={STEEL_DARK} height={26} rx={5} width={16} x={98} y={44} {...line} />
      <Part
        d="M26 18H94Q105 18 105 29V95Q105 106 94 106H26Q15 106 15 95V29Q15 18 26 18Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      {small ? null : <path d="M17 32H103" {...line} fill="none" strokeWidth={4} />}
      <BigEye {...eye} side={-1} x={small ? 38 : 40} />
      <BigEye {...eye} side={1} x={small ? 82 : 80} />
      <Grille line={line} mood={mood} small={small} />
      <Shine rx={8} ry={3} small={small} turn={0} x={32} y={25} />
    </>
  );
}

/** The mouth of Bolt: teeth, or an open mouth when it asks. */
function Grille({
  line,
  mood,
  small,
}: Pick<CharacterDrawingProps, "mood" | "small"> & { line: ReturnType<typeof outline> }) {
  if (mood === "asks")
    return <Mouth mood={mood} width={small ? 17 : 13} x={60} y={small ? 88 : 86} />;
  if (small) return <path d="M42 91H78" {...fold(small)} />;
  return (
    <>
      <rect fill={PLATE} height={16} rx={5} width={48} x={36} y={79} {...line} strokeWidth={4} />
      {TEETH.map(x => (
        <path d={`M${x} 80V94`} key={x} {...line} strokeWidth={3} />
      ))}
    </>
  );
}

export function Visor({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  return (
    <>
      <Part
        d="M58 24C52 8 70 3 88 7C106 11 115 26 112 46C104 34 94 30 82 32Z"
        fill={PLUME}
        shade={PLUME_DARK}
        small={small}
        tones={tones}
      />
      <Part
        d="M54 18C82 18 97 32 97 54V82C97 88 95 91 90 95L62 112Q54 116 46 112L18 95C13 91 11 88 11 82V54C11 32 26 18 54 18Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      >
        <path d={small ? "M6 46H102V77H54L6 77Z" : "M6 49H102V73L54 80L6 73Z"} fill={SCREEN} />
      </Part>
      <path
        d={small ? "M11 46H97M11 77H97" : "M11 49H97M11 73L54 80L97 73"}
        {...line}
        fill="none"
        strokeWidth={small ? 6 : 4.5}
      />
      <ScreenFace glow="#ffd35c" mood={mood} size={0.9} small={small} x={54} y={small ? 61 : 62} />
      {small ? null : (
        <path d="M54 81V101M40 88V94M68 88V94" {...line} fill="none" strokeWidth={4} />
      )}
      <Shine small={small} x={30} y={35} />
    </>
  );
}

export function Hex({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  return (
    <>
      <Part
        d="M36 13H84Q89 13 92 18L112 55Q114 60 112 65L92 102Q89 107 84 107H36Q31 107 28 102L8 65Q6 60 8 55L28 18Q31 13 36 13Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      {small ? null : <circle cx={60} cy={60} fill={tones.light} r={39} />}
      <circle cx={60} cy={60} fill={SCREEN} r={small ? 36 : 33} {...line} />
      <ScreenFace drop={16} gap={26} glow="#9df0a8" mood={mood} small={small} y={57} />
      <Shine rx={8} ry={3.5} small={small} turn={-58} x={26} y={36} />
    </>
  );
}
