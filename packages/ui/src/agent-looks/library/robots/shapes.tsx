/** Robots with one clear shape: a capsule, a dome, a diamond, a helmet and a bucket. */
import type { CharacterDrawingProps } from "../../contract";
import { Eye, Mouth, Part, Shine } from "../draw";
import { outline } from "../strokes";
import { PLATE, PLATE_DARK, STEEL, STEEL_DARK } from "../metal";
import { ScreenFace } from "../screen";
import { SCREEN } from "../screen-colors";

const AMBER = "#ffd35c";
const LIME = "#9df0a8";

export function PillHead({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  return (
    <>
      <rect fill={STEEL_DARK} height={26} rx={5} width={16} x={16} y={40} {...line} />
      <rect fill={STEEL_DARK} height={26} rx={5} width={16} x={88} y={40} {...line} />
      <Part
        d="M60 7C80 7 94 21 94 40V80C94 99 80 113 60 113S26 99 26 80V40C26 21 40 7 60 7Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      >
        <path d="M0 80H120V120H0Z" fill={PLATE} />
        {small ? null : <path d="M86 80H120V120H40L62 108C78 106 86 96 86 80Z" fill={PLATE_DARK} />}
      </Part>
      <path d="M26 80H94" {...line} fill="none" />
      <rect
        fill={SCREEN}
        height={small ? 38 : 34}
        rx={small ? 15 : 16}
        width={small ? 56 : 50}
        x={small ? 32 : 35}
        y={small ? 33 : 36}
        {...line}
        strokeWidth={small ? 5 : 4.5}
      />
      <ScreenFace gap={24} mood={mood} size={0.92} small={small} y={small ? 52 : 53} />
      {small ? null : <Mouth mood={mood} width={7} x={60} y={92} />}
      <Shine small={small} x={43} y={23} />
    </>
  );
}

/** One lens in a dome. */
export function Dome({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  return (
    <>
      <path d="M46 22V11Q46 7 50 7H70Q74 7 74 11V22Z" fill={STEEL_DARK} {...line} />
      <Part
        d="M15 92V66C15 36 34 17 60 17S105 36 105 66V92Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <Part
        d="M18 84H102Q113 84 113 96T102 109H18Q7 109 7 96T18 84Z"
        fill={STEEL}
        shade={STEEL_DARK}
        small={small}
        tones={tones}
      />
      <circle
        cx={60}
        cy={53}
        fill={PLATE}
        r={small ? 28 : 27}
        {...line}
        strokeWidth={small ? 7 : 5}
      />
      <circle cx={60} cy={53} fill={SCREEN} r={small ? 23 : 20} />
      <Eye
        glint={false}
        ink={AMBER}
        mood={mood}
        size={small ? 1.2 : 1.35}
        small={small}
        x={60}
        y={53}
      />
      {small ? null : (
        <path d="M30 97H42M54 97H66M78 97H90" {...line} fill="none" strokeWidth={4} />
      )}
      <Shine small={small} x={30} y={44} turn={-50} />
    </>
  );
}

/** A diamond with a band across it. */
export function Kite({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  return (
    <>
      <Part
        d="M52 11Q60 3 68 11L109 52Q117 60 109 68L68 109Q60 117 52 109L11 68Q3 60 11 52Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <rect
        fill={SCREEN}
        height={small ? 36 : 31}
        rx={small ? 16 : 15}
        width={small ? 74 : 74}
        x={23}
        y={small ? 41 : 43}
        {...line}
        strokeWidth={small ? 5 : 4.5}
      />
      <ScreenFace
        gap={30}
        glow={LIME}
        mood={mood}
        size={0.95}
        small={small}
        y={small ? 59 : 58.5}
      />
      {small ? null : (
        <>
          <circle cx={60} cy={26} fill={tones.light} r={6} {...line} strokeWidth={4} />
          <Mouth mood={mood} width={7} x={60} y={86} />
        </>
      )}
      <Shine rx={8} ry={3.5} small={small} turn={-45} x={35} y={36} />
    </>
  );
}

const TEE_VISOR =
  "M29 45H91Q99 45 99 53V62Q99 70 91 70H74V86Q74 94 66 94H54Q46 94 46 86V70H29Q21 70 21 62V53Q21 45 29 45Z";

/** The visor has the shape of a T: the eyes are in the bar, and the mouth is in the stem. */
export function Tee({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  const wing = { fill: AMBER, shade: "#d99a2b", small, tones };
  return (
    <>
      <Part d="M22 46L6 30V72L22 78Z" {...wing} />
      <Part d="M98 46L114 30V72L98 78Z" {...wing} />
      <Part d="M48 26C46 12 52 6 60 6S74 12 72 26Z" {...wing} />
      <Part
        d="M60 17C88 17 106 34 106 60C106 82 100 98 86 108Q80 112 60 112T34 108C20 98 14 82 14 60C14 34 32 17 60 17Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <path d={TEE_VISOR} fill={SCREEN} {...line} strokeWidth={small ? 5 : 4.5} />
      <ScreenFace
        drop={25}
        gap={small ? 38 : 40}
        mood={mood}
        size={small ? 0.9 : 0.95}
        small={small}
        y={57.5}
      />
      <Shine small={small} x={36} y={33} />
    </>
  );
}

/** A bucket with its handle up. */
export function Pail({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  return (
    <>
      <path d="M17 38C17 -4 103 -4 103 38" {...line} fill="none" strokeWidth={small ? 9 : 7} />
      <Part
        d="M16 42H104L95 103Q94 112 85 112H35Q26 112 25 103Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <Part
        d="M15 31H105Q113 31 113 39T105 47H15Q7 47 7 39T15 31Z"
        fill={tones.light}
        shade={tones.base}
        small={small}
        tones={tones}
      />
      <rect
        fill={SCREEN}
        height={small ? 38 : 30}
        rx={9}
        width={small ? 64 : 60}
        x={small ? 28 : 30}
        y={small ? 58 : 56}
        {...line}
        strokeWidth={small ? 5 : 4.5}
      />
      <ScreenFace gap={28} glow={AMBER} mood={mood} size={0.92} small={small} y={small ? 77 : 71} />
      {small ? null : <Mouth mood={mood} width={7} x={60} y={97} />}
    </>
  );
}
