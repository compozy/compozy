/** Soft monsters: a ghost, a ball of fur, a slime, a snow beast and a cloud. */
import type { CharacterDrawingProps } from "../../contract";
import { BigEye } from "../big-eye";
import { Face, Mouth, Part, Shine } from "../draw";
import { CREAM, FACE_INK, fold, HORN, HORN_SHADE, outline } from "../strokes";

const CHEEK = "#f59ab0";

export function Boo({ tones, mood, small }: CharacterDrawingProps) {
  return (
    <>
      <Part
        d="M60 8C88 8 104 28 104 56V100C104 113 92 113 88 104C84 96 77 97 74 105C70 114 50 114 46 105C43 97 36 96 32 104C28 113 16 113 16 100V56C16 28 32 8 60 8Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      {small ? null : (
        <g fill={CHEEK} opacity={0.7}>
          <ellipse cx={33} cy={64} rx={7} ry={4.5} />
          <ellipse cx={87} cy={64} rx={7} ry={4.5} />
        </g>
      )}
      <Shine rx={10} ry={5.5} small={small} x={36} y={28} />
      <Face drop={23} gap={30} mood={mood} size={1.2} small={small} y={small ? 52 : 47} />
    </>
  );
}

const FUR = { points: 15, out: 55, in: 43, middle: 60 };

/** A round shape with soft points, all turned a little to one side. */
function furPath(): string {
  const step = (Math.PI * 2) / FUR.points;
  const at = (radius: number, angle: number) =>
    `${(FUR.middle + radius * Math.sin(angle)).toFixed(1)} ${(FUR.middle - radius * Math.cos(angle)).toFixed(1)}`;
  const points = Array.from({ length: FUR.points }, (_, index) => {
    const turn = index * step;
    return `Q${at(FUR.in + 6, turn + step * 0.15)} ${at(FUR.out, turn + step * 0.55)}Q${at(FUR.in + 5, turn + step * 0.8)} ${at(FUR.in, turn + step)}`;
  });
  return `M${at(FUR.in, 0)}${points.join("")}Z`;
}
const FUR_PATH = furPath();

export function Fuzz({ tones, mood, small }: CharacterDrawingProps) {
  const eye = { mood, small, tones, lid: tones.light, r: small ? 19 : 17, y: small ? 56 : 51 };
  return (
    <>
      <Part d={FUR_PATH} fill={tones.base} shade={tones.dark} small={small} tones={tones} />
      <BigEye {...eye} side={-1} x={small ? 41 : 43} />
      <BigEye {...eye} side={1} x={small ? 79 : 77} />
      {small ? null : <Mouth mood={mood} width={10} x={60} y={78} />}
    </>
  );
}

export function Goo({ tones, mood, small }: CharacterDrawingProps) {
  return (
    <>
      {small ? null : (
        <circle cx={101} cy={19} fill={tones.light} r={8} {...outline(tones, small)} />
      )}
      <Part
        d="M54 16C82 14 104 34 107 62V84C107 98 91 98 91 85C91 76 79 76 79 87V101C79 116 59 116 59 101V95C59 86 48 86 48 95C48 107 32 107 32 95V89C32 82 22 81 21 87C19 97 9 92 9 80V62C10 36 28 18 54 16Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <Shine rx={12} ry={6} small={small} x={31} y={35} />
      {small ? null : <circle cx={82} cy={33} fill="#fff" opacity={0.4} r={4} />}
      <Face gap={34} mood={mood} size={1.05} small={small} x={57} y={small ? 55 : 50} />
    </>
  );
}

export function Yeti({ tones, mood, small }: CharacterDrawingProps) {
  const horn = { fill: HORN, shade: HORN_SHADE, small, tones };
  return (
    <>
      <Part d="M34 36C22 32 18 20 24 8C31 16 40 18 48 24Z" {...horn} move={{ x: 2, y: -5 }} />
      <Part d="M86 36C98 32 102 20 96 8C89 16 80 18 72 24Z" {...horn} move={{ x: -5, y: -3 }} />
      <Part
        d="M60 14C84 14 100 30 102 52L112 62L104 70L111 84L100 88L101 102L88 99L80 112L70 103L60 113L50 103L40 112L32 99L19 102L20 88L9 84L16 70L8 62L18 52C20 30 36 14 60 14Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <path
        d="M60 42C70 32 91 36 91 56C91 78 80 90 60 90S29 78 29 56C29 36 50 32 60 42Z"
        fill={CREAM}
        {...outline(tones, small)}
        strokeWidth={small ? 5 : 4}
      />
      <Face
        brows={false}
        gap={small ? 27 : 28}
        mood={mood}
        mouth={false}
        small={small}
        y={small ? 62 : 58}
      />
      {small ? null : (
        <>
          {mood === "asks" ? (
            <Mouth mood={mood} width={8} x={60} y={76} />
          ) : (
            <path
              d={mood === "problem" ? "M48 80Q60 71 72 80" : "M47 76Q60 82 73 76"}
              {...fold(false)}
            />
          )}
          {mood === "awake" ? (
            <path
              d="M50 77l2-7 5 8zM70 77l-2-7-5 8z"
              fill="#fff"
              stroke={FACE_INK}
              strokeLinejoin="round"
              strokeWidth={2.5}
            />
          ) : null}
        </>
      )}
    </>
  );
}

export function Storm({ tones, mood, small }: CharacterDrawingProps) {
  return (
    <>
      <path
        d={
          small
            ? "M52 76L38 98H54L48 115L82 90H66L74 76Z"
            : "M54 80L42 98H56L50 114L80 92H66L74 80Z"
        }
        fill="#ffd34d"
        {...outline(tones, small)}
      />
      <Part
        d="M31 86C16 86 7 76 7 63C7 50 16 42 28 41C30 22 44 9 63 10C80 11 91 21 94 36C106 38 113 48 113 61C113 76 104 86 89 86Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <Shine rx={11} ry={6} small={small} x={48} y={25} />
      <Face gap={36} mood={mood} size={1.05} small={small} y={small ? 55 : 50} />
    </>
  );
}
