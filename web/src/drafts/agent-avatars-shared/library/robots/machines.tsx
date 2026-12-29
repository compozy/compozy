/** Robots with moving parts: treads, a key, rotors, antennas, a speaker, dishes and a claw. */
import type { CharacterDrawingProps, HeadMood } from "../../contract";
import { BigEye } from "../big-eye";
import { Mouth, Part, Shine } from "../draw";
import { outline } from "../strokes";
import { PLATE, STEEL, STEEL_DARK } from "../metal";
import { ScreenFace } from "../screen";
import { SCREEN } from "../screen-colors";

const RUBBER = "#5f6877";
const RUBBER_DARK = "#474f5d";
const LIME = "#9df0a8";
const LAMP = "#ffd35c";

/** A head on two tank treads. */
export function Tread({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  return (
    <>
      <rect fill={STEEL_DARK} height={20} width={26} x={47} y={66} {...line} />
      <Part
        d="M24 78H96Q113 78 113 94.5T96 111H24Q7 111 7 94.5T24 78Z"
        fill={RUBBER}
        shade={RUBBER_DARK}
        small={small}
        tones={tones}
      />
      {[27, 60, 93].map(x => (
        <circle cx={x} cy={94.5} fill={STEEL} key={x} r={small ? 7 : 7.5} />
      ))}
      <path d="M90 16V8" {...line} fill="none" />
      <Part
        d="M30 13H90Q104 13 104 27V56Q104 70 90 70H30Q16 70 16 56V27Q16 13 30 13Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <rect
        fill={SCREEN}
        height={small ? 38 : 37}
        rx={10}
        width={small ? 68 : 64}
        x={small ? 26 : 28}
        y={small ? 23 : 23}
        {...line}
        strokeWidth={small ? 5 : 4.5}
      />
      <ScreenFace drop={12} gap={29} mood={mood} size={0.92} small={small} y={small ? 42 : 38} />
    </>
  );
}

/** Where the needle of the dial points. */
const NEEDLE: Readonly<Record<HeadMood, number>> = {
  awake: -20,
  working: 45,
  asks: 0,
  problem: 80,
  asleep: -80,
};

/** A tin robot with a dial on its forehead and a key on its side. */
export function Dial({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  const eye = { mood, small, tones, lid: tones.base, r: small ? 16 : 13.5, y: small ? 66 : 69 };
  return (
    <>
      <path d="M90 64H102" {...line} fill="none" strokeWidth={small ? 10 : 9} />
      <circle cx={104} cy={51} fill={STEEL} r={8.5} {...line} />
      <circle cx={104} cy={77} fill={STEEL} r={8.5} {...line} />
      <Part
        d="M30 13H74Q80 13 82 19L92 99Q93 110 82 110H22Q11 110 12 99L22 19Q24 13 30 13Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <circle
        cx={52}
        cy={small ? 35 : 37}
        fill={PLATE}
        r={small ? 10 : 14}
        {...line}
        strokeWidth={small ? 6 : 4.5}
      />
      {small ? null : (
        <path
          d="M52 39V29"
          {...line}
          strokeWidth={3.5}
          transform={`rotate(${NEEDLE[mood]} 52 39)`}
        />
      )}
      <BigEye {...eye} side={-1} x={small ? 33 : 35} />
      <BigEye {...eye} side={1} x={small ? 71 : 69} />
      <Mouth mood={mood} width={small ? 10 : 9} x={52} y={small ? 95 : 93} />
    </>
  );
}

/** A small drone with two rotors. */
export function Buzz({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  return (
    <>
      <path d="M36 52L26 24M84 52L94 24M42 100V111H30M78 100V111H90" {...line} fill="none" />
      <ellipse cx={28} cy={20} fill={STEEL} rx={21} ry={small ? 7 : 6.5} {...line} />
      <ellipse cx={92} cy={20} fill={STEEL} rx={21} ry={small ? 7 : 6.5} {...line} />
      <Part
        d="M60 37C92 37 112 50 112 70S92 104 60 104S8 90 8 70S28 37 60 37Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <rect
        fill={SCREEN}
        height={small ? 42 : 40}
        rx={20}
        width={small ? 74 : 68}
        x={small ? 23 : 26}
        y={small ? 50 : 51}
        {...line}
        strokeWidth={small ? 5 : 4.5}
      />
      <ScreenFace drop={13} gap={32} glow={LIME} mood={mood} small={small} y={small ? 71 : 67} />
      <Shine rx={9} ry={4} small={small} x={29} y={51} />
    </>
  );
}

/** Two large antennas with lamps. */
export function Twig({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  const rods = "M46 56L27 22M74 56L93 22";
  return (
    <>
      <path d={rods} {...line} fill="none" strokeWidth={small ? 16 : 14} />
      <path d={rods} fill="none" stroke={STEEL} strokeWidth={small ? 4 : 5} />
      <circle cx={24} cy={18} fill={LAMP} r={12} {...line} />
      <circle cx={96} cy={18} fill={LAMP} r={12} {...line} />
      <Part
        d="M34 48H86Q98 48 103 58L112 78Q115 86 110 92L98 107Q94 112 87 112H33Q26 112 22 107L10 92Q5 86 8 78L17 58Q22 48 34 48Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <rect
        fill={SCREEN}
        height={small ? 40 : 40}
        rx={16}
        width={small ? 72 : 66}
        x={small ? 24 : 27}
        y={small ? 60 : 60}
        {...line}
        strokeWidth={small ? 5 : 4.5}
      />
      <ScreenFace drop={13} gap={32} glow={LAMP} mood={mood} small={small} y={small ? 80 : 76} />
      <Shine rx={4} ry={3} small={small} x={20} y={14} />
    </>
  );
}

/** How far the speaker moves. */
const CONE: Readonly<Record<HeadMood, number>> = {
  awake: 8,
  working: 10,
  asks: 13,
  problem: 6,
  asleep: 5,
};

/** A speaker is the mouth. */
export function Boom({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  return (
    <>
      <rect fill={STEEL_DARK} height={30} rx={5} width={16} x={5} y={64} {...line} />
      <rect fill={STEEL_DARK} height={30} rx={5} width={16} x={99} y={64} {...line} />
      <Part
        d="M35 7H85Q95 7 95 17V44H25V17Q25 7 35 7Z"
        fill={tones.light}
        shade={tones.base}
        small={small}
        tones={tones}
      />
      <Part
        d="M29 44H91Q106 44 106 59V98Q106 113 91 113H29Q14 113 14 98V59Q14 44 29 44Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <rect
        fill={SCREEN}
        height={small ? 34 : 25}
        rx={small ? 10 : 11}
        width={small ? 70 : 56}
        x={small ? 25 : 32}
        y={small ? 9 : 14}
        {...line}
        strokeWidth={small ? 5 : 4}
      />
      <ScreenFace gap={29} mood={mood} size={small ? 0.85 : 0.88} small={small} y={26.5} />
      <circle
        cx={60}
        cy={79}
        fill={STEEL}
        r={small ? 24 : 26}
        {...line}
        strokeWidth={small ? 6 : 4.5}
      />
      <circle cx={60} cy={79} fill={SCREEN} r={small ? 17 : 20} />
      <circle cx={60} cy={79} fill={STEEL_DARK} r={CONE[mood]} />
      {small ? null : (
        <path d="M24 55V55.1M96 55V55.1M24 102V102.1M96 102V102.1" {...line} strokeWidth={6} />
      )}
    </>
  );
}

/** One large radio dish, to hear far places. */
export function Dish({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  return (
    <>
      <path d="M60 64V44" {...line} fill="none" strokeWidth={small ? 16 : 15} />
      <g transform="rotate(-16 60 34)">
        <Part
          d="M18 24H102C98 44 82 53 60 53S22 44 18 24Z"
          fill={STEEL}
          shade={STEEL_DARK}
          small={small}
          tones={tones}
        />
        {small ? null : <ellipse cx={60} cy={24} fill={STEEL_DARK} rx={42} ry={7} {...line} />}
        <path d="M60 24V12" {...line} fill="none" />
        <circle cx={60} cy={11} fill={LAMP} r={small ? 6 : 5.5} {...line} />
      </g>
      <Part
        d="M31 60H89Q105 60 105 76V96Q105 112 89 112H31Q15 112 15 96V76Q15 60 31 60Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <rect
        fill={SCREEN}
        height={small ? 36 : 34}
        rx={14}
        width={small ? 70 : 64}
        x={small ? 25 : 28}
        y={small ? 68 : 69}
        {...line}
        strokeWidth={small ? 5 : 4.5}
      />
      <ScreenFace drop={12} gap={30} mood={mood} size={0.88} small={small} y={small ? 86 : 83} />
    </>
  );
}

/** The claw of a crane. */
export function Claw({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  const prong = { fill: STEEL, shade: STEEL_DARK, small, tones };
  const eye = { mood, small, tones, lid: tones.base, r: small ? 16 : 14, y: small ? 56 : 54 };
  return (
    <>
      <path d="M60 24V7" {...line} fill="none" strokeWidth={small ? 10 : 9} />
      <Part d="M26 70L7 88L15 112L40 113L34 100L29 92L46 84Z" {...prong} />
      <Part d="M94 70L113 88L105 112L80 113L86 100L91 92L74 84Z" {...prong} />
      <Part
        d="M44 17H76Q80 17 83 20L104 38Q107 41 107 45V70Q107 74 104 77L93 88Q90 91 86 91H34Q30 91 27 88L16 77Q13 74 13 70V45Q13 41 16 38L37 20Q40 17 44 17Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      {small ? null : <path d="M28 33H92" {...line} fill="none" strokeWidth={4} />}
      <BigEye {...eye} side={-1} x={small ? 38 : 40} />
      <BigEye {...eye} side={1} x={small ? 82 : 80} />
      {small && mood !== "asks" ? null : (
        <Mouth mood={mood} width={small ? 11 : 8} x={60} y={small ? 78 : 77} />
      )}
    </>
  );
}
