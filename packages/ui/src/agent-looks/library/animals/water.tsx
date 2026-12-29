/** Animals of the water and the cold. */
import type { CharacterDrawingProps } from "../../contract";
import { BigEye } from "../big-eye";
import { Face, Mouth, Part, Shine } from "../draw";
import { FACE_INK, fold, HORN, HORN_SHADE } from "../strokes";
import { Crease } from "../people/kit";
import { BEAK, MUZZLE, PINK } from "./colors";
import { LEFT_AND_RIGHT, pairMove } from "./pair";

export function Frog({ tones, mood, small }: CharacterDrawingProps) {
  const on = { tones, small };
  const eye = { lid: tones.light, mood, r: small ? 17 : 15, small, tones, y: small ? 33 : 32 };
  return (
    <>
      <Part
        {...on}
        d="M12 50C6 28 18 9 36 9C50 9 57 18 58 28H62C63 18 70 9 84 9C102 9 114 28 108 50C113 56 115 64 114 74C112 98 90 110 60 110C30 110 8 98 6 74C5 64 7 56 12 50Z"
        fill={tones.base}
        shade={tones.dark}
      >
        <path d="M0 78C30 92 90 92 120 78V120H0Z" fill={tones.light} />
        {small ? null : (
          <g fill={PINK} opacity={0.75}>
            <ellipse cx={21} cy={70} rx={7} ry={4.5} />
            <ellipse cx={99} cy={70} rx={7} ry={4.5} />
          </g>
        )}
      </Part>
      <BigEye {...eye} side={-1} x={36} />
      <BigEye {...eye} side={1} x={84} />
      <FrogMouth mood={mood} small={small} />
      {small ? null : <path d="M55 58v1M65 58v1" {...fold(false, FACE_INK)} />}
    </>
  );
}

/** A frog without its wide mouth is only a green shape, so the small drawing has it too. */
function FrogMouth({ mood, small }: { mood: CharacterDrawingProps["mood"]; small: boolean }) {
  if (mood === "asks") {
    return <path d="M44 72h32c0 14-6 21-16 21s-16-7-16-21Z" fill={FACE_INK} />;
  }
  const curve = { awake: 18, working: 10, problem: -14, asleep: 9 }[mood];
  const y = mood === "problem" ? 84 : 74;
  return <path d={`M30 ${y}q30 ${curve} 60 0`} {...fold(small, FACE_INK)} />;
}

export function Axolotl({ tones, mood, small }: CharacterDrawingProps) {
  const on = { tones, small };
  return (
    <>
      {LEFT_AND_RIGHT.map(({ side, mirror }) => (
        <g key={side} transform={mirror}>
          {[
            "M34 52C20 44 11 30 14 11C15 7 20 6 23 9C35 18 44 30 45 44Z",
            "M30 66C17 67 7 60 4 48C3 44 6 40 10 40C22 40 33 46 38 56Z",
            "M32 84C23 93 12 94 5 88C3 85 3 80 6 77C15 69 25 68 34 70Z",
          ].map(d => (
            <Part
              {...on}
              key={d}
              d={d}
              fill={tones.dark}
              shade={tones.dark}
              move={pairMove(side)}
            />
          ))}
        </g>
      ))}
      <Part
        {...on}
        d="M60 30C86 30 100 47 100 70C100 94 84 108 60 108C36 108 20 94 20 70C20 47 34 30 60 30Z"
        fill={tones.base}
        shade={tones.dark}
      >
        {small ? null : (
          <g fill={tones.dark} opacity={0.7}>
            <ellipse cx={30} cy={80} rx={7} ry={4.5} />
            <ellipse cx={90} cy={80} rx={7} ry={4.5} />
            <circle cx={52} cy={43} r={2.6} />
            <circle cx={61} cy={40} r={2} />
            <circle cx={70} cy={44} r={2.6} />
          </g>
        )}
      </Part>
      <Shine small={small} x={36} y={48} />
      <Face mood={mood} mouth={false} ink={FACE_INK} gap={small ? 42 : 48} small={small} y={68} />
      {small ? null : <Mouth ink={FACE_INK} mood={mood} width={13} x={60} y={81} />}
    </>
  );
}

export function Penguin({ tones, mood, small }: CharacterDrawingProps) {
  const on = { tones, small };
  return (
    <>
      <Part
        {...on}
        d="M52 20C44 18 40 12 41 5C49 5 54 8 57 12C59 7 63 4 69 4C71 11 68 17 64 21Z"
        fill={tones.base}
        shade={tones.dark}
        move={{ x: -3, y: -3 }}
      />
      <Part
        {...on}
        d="M60 15C90 15 107 38 107 68C107 97 88 114 60 114C32 114 13 97 13 68C13 38 30 15 60 15Z"
        fill={tones.base}
        shade={tones.dark}
      />
      <Part
        {...on}
        d="M60 52C65 38 77 33 86 40C97 49 98 70 91 86C85 98 74 105 60 105C46 105 35 98 29 86C22 70 23 49 34 40C43 33 55 38 60 52Z"
        fill={MUZZLE.base}
        shade={MUZZLE.shade}
      />
      <Shine small={small} x={31} y={36} />
      <Face brows={false} mood={mood} mouth={false} ink={FACE_INK} gap={34} small={small} y={64} />
      {mood === "asks" ? (
        <Part
          {...on}
          d="M46 78C50 72 70 72 74 78C72 92 66 98 60 98C54 98 48 92 46 78Z"
          fill={FACE_INK}
          shade={FACE_INK}
        />
      ) : null}
      <Part
        {...on}
        d="M60 72C69 72 77 76 77 80C77 85 67 92 60 92C53 92 43 85 43 80C43 76 51 72 60 72Z"
        fill={BEAK.base}
        shade={BEAK.shade}
        move={{ x: -3, y: -5 }}
      />
    </>
  );
}

export function Octopus({ tones, mood, small }: CharacterDrawingProps) {
  const on = { tones, small };
  return (
    <>
      <Part
        {...on}
        d="M60 6C90 6 105 28 104 54C103 68 100 76 107 81C117 87 118 109 103 110C94 110 89 105 87 98C85 111 80 115 74 115C67 115 62 110 60 101C58 110 53 115 46 115C40 115 35 111 33 98C31 105 26 110 17 110C2 109 3 87 13 81C20 76 17 68 16 54C15 28 30 6 60 6Z"
        fill={tones.base}
        shade={tones.dark}
      >
        {small ? null : (
          <g fill={tones.light}>
            <circle cx={80} cy={24} r={5} />
            <circle cx={90} cy={36} r={3.4} />
            <circle cx={70} cy={17} r={2.8} />
          </g>
        )}
        <Crease small={small} color={tones.dark} d="M42 98v6M78 98v6" />
      </Part>
      <Shine small={small} x={36} y={27} />
      <Face mood={mood} ink={FACE_INK} gap={34} drop={18} small={small} y={58} />
    </>
  );
}

export function Narwhal({ tones, mood, small }: CharacterDrawingProps) {
  const on = { tones, small };
  return (
    <>
      <Part
        {...on}
        d="M49 50L58 6C58 3 62 3 62 6L71 50Z"
        fill={HORN}
        shade={HORN_SHADE}
        move={{ x: -6, y: 0 }}
      >
        <Crease small={small} color={HORN_SHADE} d="M54 22L66 27M52 33L68 39" />
      </Part>
      {LEFT_AND_RIGHT.map(({ side, mirror }) => (
        <g key={side} transform={mirror}>
          <Part
            {...on}
            d="M24 76C12 76 5 84 5 95C5 100 9 102 14 100C22 97 28 94 34 92Z"
            fill={tones.dark}
            shade={tones.dark}
          />
        </g>
      ))}
      <Part
        {...on}
        d="M60 40C90 40 107 56 107 78C107 101 88 114 60 114C32 114 13 101 13 78C13 56 30 40 60 40Z"
        fill={tones.base}
        shade={tones.dark}
      >
        <path d="M6 88C30 98 90 98 114 88V122H6Z" fill={MUZZLE.base} />
      </Part>
      <Shine small={small} x={33} y={55} />
      <Face mood={mood} mouth={false} ink={FACE_INK} gap={small ? 44 : 50} small={small} y={72} />
      {small ? null : <Mouth ink={FACE_INK} mood={mood} width={9} x={60} y={82} />}
    </>
  );
}
