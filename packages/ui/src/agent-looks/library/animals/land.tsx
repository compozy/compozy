/** Animals of the house and the open land. */
import type { CharacterDrawingProps } from "../../contract";
import { Face, Mouth, Part, Shine } from "../draw";
import { FACE_INK, fold } from "../strokes";
import { Crease } from "../people/kit";
import { lobes, oval } from "../people/paths";
import { Nose } from "./parts";
import { MUZZLE, PINK } from "./colors";
import { LEFT_AND_RIGHT, pairMove } from "./pair";

export function Cat({ tones, mood, small }: CharacterDrawingProps) {
  const on = { tones, small };
  return (
    <>
      <Part
        {...on}
        d="M14 58L13 14C13 8 18 6 23 10L42 27C54 23 66 23 78 27L97 10C102 6 107 8 107 14L106 58C113 90 92 109 60 109C28 109 7 90 14 58Z"
        fill={tones.base}
        shade={tones.dark}
      >
        <path d="M21 40L21 20L38 34ZM99 40L99 20L82 34Z" fill={PINK} />
        {small ? null : (
          <path d="M55 20h10l-5 22ZM42 20h8l1 15ZM78 20h-8l-1 15Z" fill={tones.dark} />
        )}
        <path d={`${oval(50, 93, 14, 12)}${oval(70, 93, 14, 12)}`} fill={tones.light} />
      </Part>
      <Face mood={mood} mouth={false} ink={FACE_INK} gap={40} small={small} y={64} />
      <Nose y={small ? 84 : 82} w={small ? 9 : 6} h={small ? 8 : 5} />
      {small ? null : (
        <>
          <Mouth ink={FACE_INK} mood={mood} width={6} x={60} y={93} />
          <path
            d="M8 74l15 3M8 88l15-3M112 74l-15 3M112 88l-15-3"
            {...fold(false, tones.ink)}
            strokeWidth={3}
          />
        </>
      )}
    </>
  );
}

export function Rabbit({ tones, mood, small }: CharacterDrawingProps) {
  const on = { tones, small };
  return (
    <>
      <Part
        {...on}
        d="M34 58C22 42 17 24 23 11C27 3 38 3 43 11C49 22 51 38 50 54Z"
        fill={tones.base}
        shade={tones.dark}
      >
        <path d="M36 50C29 38 26 26 30 16C32 12 36 12 38 16C42 26 43 38 42 50Z" fill={PINK} />
      </Part>
      <Part
        {...on}
        d="M70 54C69 38 71 22 77 11C82 3 93 3 97 11C103 24 98 42 86 58Z"
        fill={tones.base}
        shade={tones.dark}
      >
        <path d="M78 50C77 38 78 26 82 16C84 12 88 12 90 16C94 26 91 38 84 50Z" fill={PINK} />
      </Part>
      <Part
        {...on}
        d="M60 44C88 44 106 58 106 80C106 102 88 114 60 114C32 114 14 102 14 80C14 58 32 44 60 44Z"
        fill={tones.base}
        shade={tones.dark}
      >
        {small ? null : (
          <g fill={PINK} opacity={0.8}>
            <ellipse cx={29} cy={90} rx={7} ry={4.5} />
            <ellipse cx={91} cy={90} rx={7} ry={4.5} />
          </g>
        )}
      </Part>
      <Face mood={mood} mouth={false} ink={FACE_INK} gap={38} small={small} y={small ? 76 : 75} />
      <Nose y={small ? 95 : 88} w={small ? 9 : 6} h={small ? 8 : 5} />
      {small ? null : <Mouth ink={FACE_INK} mood={mood} width={6} x={60} y={98} />}
    </>
  );
}

export function Elephant({ tones, mood, small }: CharacterDrawingProps) {
  const on = { tones, small };
  return (
    <>
      {LEFT_AND_RIGHT.map(({ side, mirror }) => (
        <g key={side} transform={mirror}>
          <Part
            {...on}
            d="M40 26C24 12 4 24 4 48C4 70 14 86 28 84C36 83 40 76 42 68Z"
            fill={tones.base}
            shade={tones.dark}
            move={pairMove(side)}
          >
            <path d="M34 38C22 28 13 36 13 50C13 64 20 75 28 73C34 71 36 64 36 58Z" fill={PINK} />
          </Part>
        </g>
      ))}
      <Part
        {...on}
        d="M60 12C82 12 94 28 94 50C94 66 88 76 78 82C74 86 74 92 76 98C77 101 82 101 84 98C87 93 95 95 95 101C94 111 84 116 74 115C60 114 51 104 48 90C46 84 42 82 38 78C30 72 26 62 26 50C26 28 38 12 60 12Z"
        fill={tones.base}
        shade={tones.dark}
      >
        <Crease
          small={small}
          color={tones.dark}
          d="M50 82Q60 86 70 80M53 93Q61 95 69 90M58 103Q65 103 70 98"
        />
      </Part>
      <Shine small={small} x={42} y={28} />
      <Face mood={mood} mouth={false} ink={FACE_INK} gap={34} small={small} y={54} />
    </>
  );
}

const WOOL_FACE = { base: "#f8dcc0", shade: "#e2b890" };

export function Sheep({ tones, mood, small }: CharacterDrawingProps) {
  const on = { tones, small };
  return (
    <>
      <Part
        {...on}
        d={lobes({ cx: 60, cy: 52, rx: 42, ry: 38, count: small ? 8 : 10, swell: 1.12 })}
        fill={tones.base}
        shade={tones.dark}
      />
      {LEFT_AND_RIGHT.map(({ side, mirror }) => (
        <g key={side} transform={mirror}>
          <Part
            {...on}
            d="M36 60C24 54 10 58 5 70C4 74 7 77 11 77C22 78 32 76 38 72Z"
            fill={WOOL_FACE.base}
            shade={WOOL_FACE.shade}
            move={pairMove(side)}
          />
        </g>
      ))}
      <Part
        {...on}
        d="M60 42C80 42 91 54 90 72C89 94 78 114 60 114C42 114 31 94 30 72C29 54 40 42 60 42Z"
        fill={WOOL_FACE.base}
        shade={WOOL_FACE.shade}
      />
      <Face brows={false} mood={mood} mouth={false} ink={FACE_INK} gap={30} small={small} y={76} />
      <Nose y={small ? 97 : 93} w={small ? 9 : 6} h={small ? 8 : 5} />
      {small ? null : <Mouth ink={FACE_INK} mood={mood} width={5} x={60} y={102} />}
      <Part
        {...on}
        d={lobes({ cx: 60, cy: 42, rx: 20, ry: 10, count: 6, swell: 1.05 })}
        fill={tones.light}
        shade={tones.base}
        move={{ x: -4, y: -5 }}
      />
    </>
  );
}

export function Dog({ tones, mood, small }: CharacterDrawingProps) {
  const on = { tones, small };
  return (
    <>
      <Part
        {...on}
        d="M60 12C88 12 103 32 103 60C103 92 86 112 60 112C34 112 17 92 17 60C17 32 32 12 60 12Z"
        fill={tones.base}
        shade={tones.dark}
      >
        <path
          d="M60 6C54 24 52 44 46 62C36 72 34 84 36 120H84C86 84 84 72 74 62C68 44 66 24 60 6Z"
          fill={MUZZLE.base}
        />
      </Part>
      {LEFT_AND_RIGHT.map(({ side, mirror }) => (
        <g key={side} transform={mirror}>
          <Part
            {...on}
            d="M42 18C24 12 8 26 5 50C3 68 6 86 16 88C28 89 32 74 33 58C33 42 36 30 42 18Z"
            fill={tones.dark}
            shade={tones.dark}
          />
        </g>
      ))}
      <Face mood={mood} mouth={false} ink={FACE_INK} gap={36} small={small} y={58} />
      <Nose y={small ? 82 : 78} w={small ? 14 : 11} h={small ? 11 : 8} />
      {small ? null : <Mouth ink={FACE_INK} mood={mood} width={8} x={60} y={93} />}
    </>
  );
}

export function Lion({ tones, mood, small }: CharacterDrawingProps) {
  const on = { tones, small };
  return (
    <>
      <Part {...on} d={MANE} fill={tones.dark} shade={tones.dark} />
      {[33, 87].map(x => (
        <Part {...on} key={x} d={oval(x, 36, 11)} fill={tones.light} shade={tones.base} />
      ))}
      <Part
        {...on}
        d="M60 28C84 28 96 44 96 64C96 88 82 103 60 103C38 103 24 88 24 64C24 44 36 28 60 28Z"
        fill={tones.light}
        shade={tones.base}
      />
      <path d={oval(60, 86, 20, 13)} fill={MUZZLE.base} />
      <Face mood={mood} mouth={false} ink={FACE_INK} gap={34} small={small} y={60} />
      <Nose y={small ? 82 : 79} w={small ? 12 : 9} h={small ? 10 : 7} />
      {small ? null : <Mouth ink={FACE_INK} mood={mood} width={6} x={60} y={90} />}
    </>
  );
}

/** Nine locks of hair around the head. */
const MANE = lobes({ cx: 60, cy: 61, rx: 44, ry: 43, count: 9, swell: 0.98 });
