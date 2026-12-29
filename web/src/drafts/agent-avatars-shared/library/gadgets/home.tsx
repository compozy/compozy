/** Objects from a kitchen and a bedroom: a toaster, a kettle, a lamp and an alarm clock. */
import type { CharacterDrawingProps } from "../../contract";
import { Face, Part, Shine } from "../draw";
import { outline } from "../strokes";
import { PLATE, STEEL, STEEL_DARK } from "../metal";

const BREAD = "#f0c27e";
const BREAD_DARK = "#cf9450";
const slice = (x: number) =>
  `M${x} 52V26C${x - 5} 12 ${x + 6} 8 ${x + 16} 8S${x + 37} 12 ${x + 32} 26V52Z`;

export function Toast({ tones, mood, small }: CharacterDrawingProps) {
  const bread = { fill: BREAD, shade: BREAD_DARK, small, tones };
  return (
    <>
      <Part d={slice(22)} {...bread} />
      <Part d={slice(63)} {...bread} />
      <rect fill={PLATE} height={18} rx={5} width={16} x={97} y={62} {...outline(tones, small)} />
      <Part
        d="M27 42H89C100 42 104 50 104 60V94C104 104 99 109 90 109H26C17 109 12 104 12 94V60C12 50 16 42 27 42Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <Shine rx={9} ry={4} small={small} turn={-14} x={30} y={53} />
      <Face mood={mood} small={small} x={58} y={small ? 77 : 71} />
    </>
  );
}

export function Kettle({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  const metal = { fill: tones.base, shade: tones.dark, small, tones };
  const handle = "M26 58C2 50 2 92 28 88";
  return (
    <>
      <path d={handle} {...line} fill="none" strokeWidth={small ? 17 : 15} />
      <path d={handle} fill="none" stroke={tones.dark} strokeWidth={small ? 3 : 6} />
      <Part d="M84 72C100 70 96 50 104 40L115 46C110 60 112 88 86 96Z" {...metal} />
      <circle cx={57} cy={17} fill={STEEL} r={7} {...line} />
      <Part
        d="M32 42C34 28 44 23 57 23S80 28 82 42Z"
        fill={STEEL}
        shade={STEEL_DARK}
        small={small}
        tones={tones}
      />
      <Part
        d="M30 40H84C98 52 102 66 99 82C97 98 88 109 76 109H38C26 109 17 98 15 82C12 66 16 52 30 40Z"
        {...metal}
      />
      <Shine small={small} x={33} y={54} />
      <Face mood={mood} small={small} x={57} y={small ? 74 : 68} />
    </>
  );
}

export function Bulb({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  return (
    <>
      <path d="M39 82H81V101Q81 113 70 113H50Q39 113 39 101Z" fill={STEEL} {...line} />
      {small ? null : <path d="M40 97H80" {...line} fill="none" strokeWidth={4} />}
      <Part
        d="M60 7C86 7 105 25 105 49C105 66 93 74 88 86Q87 90 82 90H38Q33 90 32 86C27 74 15 66 15 49C15 25 34 7 60 7Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <Shine rx={11} ry={6} small={small} x={36} y={26} />
      <Face gap={34} mood={mood} size={1.1} small={small} y={small ? 52 : 48} />
    </>
  );
}

export function Alarm({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  const bell = { fill: STEEL, shade: STEEL_DARK, small, tones };
  return (
    <>
      <path d="M32 98L23 110M88 98L97 110" {...line} strokeWidth={small ? 10 : 9} />
      <path d="M60 22V11M51 10H69" {...line} fill="none" strokeWidth={small ? 8 : 6} />
      <Part d="M9 42C4 22 24 6 44 15Z" {...bell} />
      <Part d="M111 42C116 22 96 6 76 15Z" {...bell} />
      <Part
        d="M60 19C86 19 105 38 105 63S86 107 60 107S15 88 15 63S34 19 60 19Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <circle
        cx={60}
        cy={63}
        fill={PLATE}
        r={small ? 34 : 32}
        {...line}
        strokeWidth={small ? 6 : 4}
      />
      <Face brows={false} gap={small ? 25 : 27} mood={mood} small={small} y={small ? 63 : 59} />
    </>
  );
}
