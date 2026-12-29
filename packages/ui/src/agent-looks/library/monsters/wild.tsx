/** Monsters from the ground: a mushroom, a cactus, a flame, a stone, a pumpkin and two visitors. */
import type { CharacterDrawingProps, HeadMood } from "../../contract";
import { BigEye } from "../big-eye";
import { Eye, Face, Mouth, Part, Shine } from "../draw";
import { CREAM, FACE_INK, fold, outline } from "../strokes";

const STEM_DARK = "#e6cfa6";

export function Shroom({ tones, mood, small }: CharacterDrawingProps) {
  return (
    <>
      <Part
        d="M34 58H86C85 76 90 88 91 98C92 109 78 113 60 113S28 109 29 98C30 88 35 76 34 58Z"
        fill={CREAM}
        shade={STEM_DARK}
        small={small}
        tones={tones}
      />
      <Part
        d="M60 7C90 7 113 26 113 50C113 63 104 67 92 66C72 63 48 63 28 66C16 67 7 63 7 50C7 26 30 7 60 7Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      >
        <g fill={CREAM}>
          <ellipse cx={58} cy={25} rx={small ? 15 : 14} ry={small ? 11 : 10} />
          <ellipse cx={22} cy={46} rx={10} ry={11} />
          <ellipse cx={95} cy={41} rx={11} ry={10} />
        </g>
      </Part>
      <Face
        brows={false}
        drop={16}
        gap={small ? 25 : 28}
        mood={mood}
        size={small ? 0.95 : 1}
        small={small}
        y={small ? 88 : 83}
      />
    </>
  );
}

const PETAL = "#f58ab4";

export function Cactus({ tones, mood, small }: CharacterDrawingProps) {
  const skin = { fill: tones.base, shade: tones.dark, small, tones };
  return (
    <>
      <Part d="M40 90H26C12 90 6 80 6 68V56C6 43 24 43 24 56V66C24 70 26 72 30 72H40Z" {...skin} />
      <Part
        d="M80 76H94C108 76 114 67 114 55V42C114 29 96 29 96 42V52C96 56 94 58 90 58H80Z"
        {...skin}
      />
      <Part
        d="M60 17C78 17 88 29 88 46V100Q88 112 76 112H44Q32 112 32 100V46C32 29 42 17 60 17Z"
        {...skin}
      />
      <g fill={PETAL} {...outline(tones, small)} strokeWidth={small ? 5 : 4}>
        <path d="M60 22C50 24 42 16 47 9C52 5 57 8 60 13C63 8 68 5 73 9C78 16 70 24 60 22Z" />
      </g>
      <Shine rx={7} ry={4} small={small} x={44} y={34} />
      <Face gap={small ? 24 : 27} mood={mood} small={small} y={small ? 60 : 53} />
      {small ? null : (
        <path
          d="M42 86v7M60 92v7M78 86v7"
          fill="none"
          stroke={tones.dark}
          strokeLinecap="round"
          strokeWidth={4}
        />
      )}
    </>
  );
}

const FIRE = "#ffd257";

export function Ember({ tones, mood, small }: CharacterDrawingProps) {
  return (
    <>
      <Part
        d="M66 6C67 24 80 30 86 40C90 36 91 30 90 24C104 38 110 56 107 74C104 98 86 113 60 113S16 98 13 74C11 56 18 44 28 34C29 42 32 46 37 48C38 30 48 18 66 6Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      >
        <path
          d="M62 42C66 54 90 58 90 82C90 100 78 110 60 110S30 100 30 82C30 66 54 60 62 42Z"
          fill={FIRE}
        />
      </Part>
      <Face mood={mood} small={small} y={small ? 82 : 78} />
    </>
  );
}

const LEAF = "#6dbb5b";

export function Pebble({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  return (
    <>
      <path d="M58 26C56 20 57 16 60 12" {...line} fill="none" />
      <path
        d="M60 14C50 14 42 10 40 4C52 2 60 6 60 14ZM60 14C62 4 74 2 84 7C80 15 70 18 60 14Z"
        fill={LEAF}
        {...line}
        strokeWidth={small ? 6 : 4.5}
      />
      <Part
        d="M38 26L80 23L105 45L112 82L93 110H29L8 86L13 50Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      >
        {small ? null : (
          <>
            <path d="M30 18L80 18L66 38L20 46Z" fill={tones.light} />
            <path d="M8 84L30 92L26 114H0Z" fill={tones.dark} />
          </>
        )}
      </Part>
      <Face gap={40} mood={mood} size={1.05} small={small} y={small ? 68 : 64} />
      {small ? null : <path d="M94 42L86 50L92 57" {...line} fill="none" strokeWidth={3.5} />}
    </>
  );
}

const STALK = "#7d9a4a";

export function Jack({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  return (
    <>
      <path d="M52 30C54 20 50 14 44 11L58 6C66 12 68 20 68 30Z" fill={STALK} {...line} />
      <Part
        d="M60 28C68 21 82 22 88 30C104 30 114 46 114 67C114 92 102 108 86 108C80 113 68 113 60 109C52 113 40 113 34 108C18 108 6 92 6 67C6 46 16 30 32 30C38 22 52 21 60 28Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      {small ? null : (
        <path
          d="M36 34C22 48 22 90 36 104M84 34C98 48 98 90 84 104"
          fill="none"
          stroke={tones.dark}
          strokeLinecap="round"
          strokeWidth={4}
        />
      )}
      <Shine small={small} x={30} y={46} />
      <Face
        gap={38}
        mood={mood}
        mouth={mood !== "awake"}
        size={1.05}
        small={small}
        y={small ? 66 : 60}
      />
      {small || mood !== "awake" ? null : (
        <path
          d="M38 80L46 84L51 79L57 85L63 79L69 85L74 79L82 80C78 98 42 98 38 80Z"
          fill={FACE_INK}
        />
      )}
    </>
  );
}

const TURN = 24;

interface LongEyeAt {
  x: number;
  y: number;
}

/** A small eye that asks has a light ring. */
function LongEyeAsks({ x, y, lean }: LongEyeAt & { lean: string }) {
  return (
    <>
      <ellipse
        cx={x}
        cy={y}
        fill={CREAM}
        rx={13}
        ry={18}
        stroke={FACE_INK}
        strokeWidth={5}
        transform={lean}
      />
      <circle cx={x} cy={y} fill={FACE_INK} r={6} />
    </>
  );
}

/** The eye looks down at the work, so it does not lean. */
function LongEyeWorks({ x, y, small }: LongEyeAt & { small: boolean }) {
  return (
    <g>
      <path
        d={`M${x - 13} ${y}Q${x} ${y - 14} ${x + 13} ${y}A13 16 0 0 1 ${x - 13} ${y}Z`}
        fill={FACE_INK}
      />
      {small ? null : <ellipse cx={x + 3} cy={y + 3} fill="#fff" rx={3.6} ry={2} />}
    </g>
  );
}

/** Long dark eyes that lean to the nose. */
function LongEye({ mood, small, side }: { mood: HeadMood; small: boolean; side: -1 | 1 }) {
  const x = 60 + side * (small ? 24 : 22);
  const y = small ? 62 : 58;
  if (mood === "problem" || mood === "asleep") {
    return <Eye mood={mood} side={side} size={small ? 1.2 : 1.5} small={small} x={x} y={y} />;
  }
  if (mood === "working") return <LongEyeWorks small={small} x={x} y={y} />;
  const lean = `rotate(${side * -TURN} ${x} ${y})`;
  if (small && mood === "asks") return <LongEyeAsks lean={lean} x={x} y={y} />;
  const grow = mood === "asks" ? 1.15 : 1;
  return (
    <g transform={lean}>
      <ellipse cx={x} cy={y} fill={FACE_INK} rx={13 * grow} ry={18 * grow} />
      {small ? null : <ellipse cx={x + 3} cy={y - 8} fill="#fff" rx={3.6} ry={5} />}
    </g>
  );
}

export function Zog({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  return (
    <>
      <path d="M42 26C40 16 34 11 26 11M78 26C80 16 86 11 94 11" {...line} fill="none" />
      <circle cx={23} cy={12} fill={tones.light} r={6} {...line} />
      <circle cx={97} cy={12} fill={tones.light} r={6} {...line} />
      <Part
        d="M60 17C92 17 111 34 109 58C107 84 82 113 60 113S13 84 11 58C9 34 28 17 60 17Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <LongEye mood={mood} side={-1} small={small} />
      <LongEye mood={mood} side={1} small={small} />
      {small ? null : <Mouth mood={mood} width={6} x={60} y={91} />}
      <Shine rx={11} ry={5} small={small} turn={-22} x={42} y={29} />
    </>
  );
}

/** Three eyes: one above two. */
export function Trio({ tones, mood, small }: CharacterDrawingProps) {
  const eye = { mood, small, tones, lid: tones.base, r: small ? 16 : 14 };
  return (
    <>
      <path d="M60 14V6M48 17L43 9M72 17L77 9" {...outline(tones, small)} fill="none" />
      <Part
        d="M60 14C78 14 85 28 93 48C101 66 112 82 111 96C110 107 98 110 60 110S10 107 9 96C8 82 19 66 27 48C35 28 42 14 60 14Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <BigEye {...eye} side={0} x={60} y={small ? 40 : 38} />
      <BigEye {...eye} side={-1} x={small ? 38 : 40} y={small ? 74 : 68} />
      <BigEye {...eye} side={1} x={small ? 82 : 80} y={small ? 74 : 68} />
      {small || mood === "asks" ? null : (
        <path
          d={mood === "problem" ? "M46 97Q60 88 74 97" : "M44 91Q60 101 76 91"}
          {...fold(false)}
        />
      )}
      {mood === "asks" && !small ? <Mouth mood={mood} width={9} x={60} y={92} /> : null}
    </>
  );
}
