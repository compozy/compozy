/** Monsters with horns, stalks, tusks and plates. */
import type { CharacterDrawingProps } from "../../contract";
import { BigEye } from "../big-eye";
import { Face, Mouth, Part, Shine } from "../draw";
import { CREAM, fold, HORN, outline } from "../strokes";

/** Two eyes on long stalks. */
export function Snoop({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  const eye = { mood, small, tones, lid: tones.base, r: small ? 21 : 19, y: 29 };
  return (
    <>
      <path d="M42 70L33 40M78 70L87 40" {...line} fill="none" strokeWidth={small ? 22 : 20} />
      <Part
        d="M60 54C88 54 107 70 109 94Q110 109 97 109H23Q10 109 11 94C13 70 32 54 60 54Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      />
      <path
        d="M43 66L34 40M77 66L86 40"
        fill="none"
        stroke={tones.base}
        strokeWidth={small ? 8 : 11}
      />
      <BigEye {...eye} side={-1} x={31} />
      <BigEye {...eye} side={1} x={89} />
      <Mouth mood={mood} width={small ? 14 : 16} x={60} y={82} />
      {small || mood !== "awake" ? null : <path d="M66 88h8v5q-4 4-8 0z" fill={CREAM} />}
      <Shine small={small} x={34} y={71} />
    </>
  );
}

/** Two tusks and one long brow. */
export function Tusk({ tones, mood, small }: CharacterDrawingProps) {
  const line = outline(tones, small);
  const skin = { fill: tones.base, shade: tones.dark, small, tones };
  const tusk = { fill: CREAM, shade: HORN, small, tones };
  return (
    <>
      <Part d="M26 42L5 34C5 52 12 64 26 66Z" {...skin} />
      <Part d="M94 42L115 34C115 52 108 64 94 66Z" {...skin} />
      <path d="M50 20C48 12 52 8 57 7M62 19C62 11 68 8 74 9" {...line} fill="none" />
      <Part
        d="M60 17C82 17 94 30 97 50C106 60 110 74 107 88C103 104 84 110 60 110S17 104 13 88C10 74 14 60 23 50C26 30 38 17 60 17Z"
        {...skin}
      />
      <Face brows={false} gap={34} mood={mood} mouth={false} small={small} y={small ? 54 : 52} />
      {small ? null : (
        <path
          d={mood === "asks" ? "M32 33Q60 24 88 33" : "M32 38Q60 32 88 38"}
          {...fold(false)}
          strokeWidth={6}
        />
      )}
      <Part
        d={
          small
            ? "M28 88C26 76 30 70 35 66C42 70 46 78 45 88Z"
            : "M31 86C29 76 32 70 36 67C42 71 45 78 44 86Z"
        }
        {...tusk}
      />
      <Part
        d={
          small
            ? "M92 88C94 76 90 70 85 66C78 70 74 78 75 88Z"
            : "M89 86C91 76 88 70 84 67C78 71 75 78 76 86Z"
        }
        {...tusk}
      />
      {mood === "asks" && !small ? (
        <Mouth mood={mood} width={11} x={60} y={86} />
      ) : (
        <path
          d={mood === "problem" ? "M26 91Q60 80 94 91" : "M26 86Q60 94 94 86"}
          {...fold(small)}
        />
      )}
    </>
  );
}

const PLATE = "#ffd166";
const PLATES = [
  { x: 60, y: 22, turn: 0 },
  { x: 34, y: 31, turn: -36 },
  { x: 86, y: 31, turn: 36 },
  { x: 17, y: 53, turn: -66 },
  { x: 103, y: 53, turn: 66 },
];

/** A round lizard with plates on its head. */
export function Rex({ tones, mood, small }: CharacterDrawingProps) {
  return (
    <>
      {PLATES.map(({ x, y, turn }) => (
        <path
          d="M-13 9L0 -15L13 9Z"
          fill={PLATE}
          key={turn}
          transform={`translate(${x} ${y}) rotate(${turn})`}
          {...outline(tones, small)}
        />
      ))}
      <Part
        d="M60 21C84 21 101 38 102 60C108 68 109 78 106 88C101 104 82 111 60 111S19 104 14 88C11 78 12 68 18 60C19 38 36 21 60 21Z"
        fill={tones.base}
        shade={tones.dark}
        small={small}
        tones={tones}
      >
        <ellipse cx={60} cy={98} fill={tones.light} rx={small ? 40 : 42} ry={24} />
      </Part>
      <Shine small={small} x={36} y={38} />
      <Face gap={42} mood={mood} mouth={false} small={small} y={small ? 58 : 55} />
      {small ? null : (
        <>
          <path d="M53 79v1M67 79v1" {...fold(false)} strokeWidth={5} />
          {mood === "asks" ? (
            <Mouth mood={mood} width={9} x={60} y={94} />
          ) : (
            <>
              <path
                d={mood === "problem" ? "M36 99Q60 88 84 99" : "M34 91Q60 101 86 91"}
                {...fold(false)}
              />
              <path
                d={
                  mood === "problem"
                    ? "M45 96l4 7 4-9zM75 96l-4 7-4-9z"
                    : "M42 94l4 8 5-6zM78 94l-4 8-5-6z"
                }
                fill={CREAM}
              />
            </>
          )}
        </>
      )}
    </>
  );
}
