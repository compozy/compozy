/** Objects that play and record: a television, a camera, a cassette, a pocket game and a disk. */
import type { CharacterDrawingProps } from "../../contract";
import { BigEye } from "../big-eye";
import { Eye, Face, Mouth, Part, Shine } from "../draw";
import { outline } from "../strokes";
import { PLATE, STEEL, STEEL_DARK } from "../metal";
import { GLOW, SCREEN } from "../screen-colors";

/** The two rods of the antenna. */
const RODS = "M58 32L34 9M62 32L88 10";

export function Telly({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  return (
    <>
      <path d={RODS} {...line} fill="none" strokeWidth={small ? 13 : 11} />
      <path d={RODS} fill="none" stroke={STEEL} strokeLinecap="round" strokeWidth={small ? 4 : 5} />
      <circle cx={33} cy={10} fill={tones.light} r={5} {...line} />
      <circle cx={88} cy={10} fill={tones.light} r={5} {...line} />
      <Part
        d="M26 29H94C106 29 112 36 112 47V90C112 101 106 108 94 108H26C14 108 8 101 8 90V47C8 36 14 29 26 29Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <rect
        fill={PLATE}
        height={small ? 52 : 54}
        rx={16}
        width={small ? 80 : 66}
        x={20}
        y={small ? 42 : 41}
        {...line}
        strokeWidth={small ? 6 : 4.5}
      />
      <Face
        brows={false}
        gap={small ? 32 : 28}
        mood={mood}
        small={small}
        x={small ? 60 : 53}
        y={small ? 68 : 63}
      />
      {small ? null : (
        <>
          <circle cx={99} cy={52} fill={STEEL} r={5} {...line} strokeWidth={3.5} />
          <circle cx={99} cy={68} fill={STEEL} r={5} {...line} strokeWidth={3.5} />
          <path d="M94 83H104M94 91H104" {...line} strokeWidth={3} />
        </>
      )}
    </>
  );
}

export function Lens({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  return (
    <>
      <Part
        d="M36 34L42 17Q44 12 50 12H70Q76 12 78 17L84 34Z"
        fill={STEEL}
        shade={STEEL_DARK}
        small={small}
        tones={tones}
      />
      <Part
        d="M22 30H98C107 30 113 36 113 45V91C113 100 107 106 98 106H22C13 106 7 100 7 91V45C7 36 13 30 22 30Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      {small ? null : <circle cx={99} cy={44} fill={PLATE} r={5} {...line} strokeWidth={3.5} />}
      <circle
        cx={60}
        cy={67}
        fill={PLATE}
        r={small ? 32 : 33}
        {...line}
        strokeWidth={small ? 7 : 5}
      />
      <circle cx={60} cy={67} fill={SCREEN} r={small ? 27 : 25} />
      <Eye
        glint={false}
        ink={GLOW}
        mood={mood}
        side={0}
        size={small ? 1.35 : 1.6}
        small={small}
        x={60}
        y={67}
      />
      {small || mood === "problem" ? null : (
        <circle cx={76} cy={54} fill="#fff" opacity={0.85} r={3} />
      )}
      <Shine rx={8} ry={3.5} small={small} turn={0} x={25} y={40} />
    </>
  );
}

export function Tape({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  const eye = { mood, small, tones, lid: STEEL, r: small ? 17 : 14.5, y: small ? 56 : 57 };
  return (
    <>
      <Part
        d="M19 21H101Q113 21 113 33V87Q113 99 101 99H19Q7 99 7 87V33Q7 21 19 21Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      {small ? null : (
        <rect fill={PLATE} height={46} rx={7} width={86} x={17} y={31} {...line} strokeWidth={4} />
      )}
      {small ? null : <path d="M26 38H94" fill="none" stroke={tones.base} strokeWidth={5} />}
      <path d="M30 99L36 85H84L90 99Z" fill={tones.dark} {...line} strokeWidth={small ? 6 : 4} />
      {small && mood === "asks" ? <Mouth mood={mood} width={11} x={60} y={82} /> : null}
      <BigEye {...eye} side={-1} x={small ? 36 : 39} />
      <BigEye {...eye} side={1} x={small ? 84 : 81} />
      {small ? null : <path d="M54 57H66" {...line} strokeWidth={4} />}
    </>
  );
}

const GAME_SCREEN = "#c9dd8b";

/** The cross and the red buttons of the game. A small one has room for one button. */
function PocketKeys({ tones, small }: Pick<CharacterDrawingProps, "tones" | "small">) {
  const line = outline(tones, small);
  return (
    <>
      <path
        d={small ? "M44 78V100M33 89H55" : "M44 77V97M34 87H54"}
        {...line}
        fill="none"
        strokeWidth={small ? 9 : 8}
      />
      <circle
        cx={small ? 80 : 70}
        cy={small ? 88 : 93}
        fill="#e5544b"
        r={small ? 7 : 5.5}
        {...line}
        strokeWidth={small ? 5 : 3.5}
      />
      {small ? null : <circle cx={86} cy={81} fill="#e5544b" r={5.5} {...line} strokeWidth={3.5} />}
    </>
  );
}

export function Pocket({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  return (
    <>
      <Part
        d="M34 7H86Q98 7 98 19V92Q98 113 78 113H34Q22 113 22 101V19Q22 7 34 7Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <rect
        fill={GAME_SCREEN}
        height={small ? 48 : 46}
        rx={8}
        width={small ? 62 : 58}
        x={small ? 29 : 31}
        y={small ? 18 : 18}
        {...line}
        strokeWidth={small ? 6 : 4.5}
      />
      <Face
        brows={false}
        drop={15}
        gap={small ? 25 : 26}
        mood={mood}
        size={small ? 0.95 : 0.9}
        small={small}
        y={small ? 42 : 37}
      />
      <PocketKeys small={small} tones={tones} />
    </>
  );
}

export function Floppy({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  return (
    <>
      <Part
        d="M21 11H86Q90 11 93 14L107 28Q110 31 110 35V99Q110 109 100 109H20Q10 109 10 99V21Q10 11 21 11Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <path
        d="M34 12H84V36Q84 41 79 41H39Q34 41 34 36Z"
        fill={STEEL}
        {...line}
        strokeWidth={small ? 6 : 4.5}
      />
      <rect
        fill={tones.dark}
        height={small ? 14 : 15}
        rx={2}
        width={small ? 9 : 9}
        x={67}
        y={18}
        {...line}
        strokeWidth={small ? 4 : 3}
      />
      <path
        d={
          small
            ? "M20 109V58Q20 51 27 51H93Q100 51 100 58V109Z"
            : "M24 108V60Q24 53 31 53H89Q96 53 96 60V108Z"
        }
        fill={PLATE}
        {...line}
        strokeWidth={small ? 6 : 4.5}
      />
      <Face brows={false} gap={30} mood={mood} small={small} y={small ? 80 : 74} />
    </>
  );
}
