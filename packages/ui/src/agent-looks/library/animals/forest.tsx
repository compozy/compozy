/** Animals of the forest and the field. */
import type { CharacterDrawingProps } from "../../contract";
import { BigEye } from "../big-eye";
import { Face, Mouth, Part, Shine } from "../draw";
import { FACE_INK, fold, HORN, HORN_SHADE } from "../strokes";
import { Crease } from "../people/kit";
import { oval, spikes } from "../people/paths";
import { Nose } from "./parts";
import { BEAK, MUZZLE, PINK } from "./colors";
import { LEFT_AND_RIGHT, pairMove } from "./pair";

export function Owl({ tones, mood, small }: CharacterDrawingProps) {
  const on = { tones, small };
  const eye = { lid: tones.light, mood, r: small ? 23 : 21, small, tones, y: small ? 54 : 53 };
  const half = small ? 24 : 22;
  return (
    <>
      <Part
        {...on}
        d="M12 7C25 17 42 18 60 18C78 18 95 17 108 7C115 32 114 58 109 78C102 102 84 113 60 113C36 113 18 102 11 78C6 58 5 32 12 7Z"
        fill={tones.base}
        shade={tones.dark}
      >
        <path d="M60 74C78 74 88 88 88 120H32C32 88 42 74 60 74Z" fill={tones.light} />
        <Crease small={small} color={tones.dark} d="M46 94q4 5 8 0M66 94q4 5 8 0M56 104q4 5 8 0" />
        <path d="M60 18L42 34L60 46L78 34Z" fill={tones.dark} />
      </Part>
      <BigEye {...eye} side={-1} x={60 - half} />
      <BigEye {...eye} side={1} x={60 + half} />
      <Part
        {...on}
        d="M60 60C66 60 71 64 70 69C69 76 64 82 60 85C56 82 51 76 50 69C49 64 54 60 60 60Z"
        fill={BEAK.base}
        shade={BEAK.shade}
        move={{ x: -4, y: -3 }}
      />
    </>
  );
}

export function Bear({ tones, mood, small }: CharacterDrawingProps) {
  const on = { tones, small };
  return (
    <>
      {[25, 95].map(x => (
        <Part {...on} key={x} d={oval(x, 28, 18)} fill={tones.base} shade={tones.dark}>
          <circle cx={x} cy={31} r={small ? 8 : 9} fill={tones.light} />
        </Part>
      ))}
      <Part
        {...on}
        d="M60 18C90 18 110 38 110 66C110 95 89 111 60 111C31 111 10 95 10 66C10 38 30 18 60 18Z"
        fill={tones.base}
        shade={tones.dark}
      />
      <Part {...on} d={oval(60, 85, small ? 25 : 24, 18)} fill={MUZZLE.base} shade={MUZZLE.shade} />
      <Nose y={small ? 82 : 77} w={small ? 13 : 9} h={small ? 11 : 7} />
      <Shine small={small} x={34} y={38} />
      <Face mood={mood} mouth={false} ink={FACE_INK} gap={40} small={small} y={56} />
      {small ? null : <Mouth ink={FACE_INK} mood={mood} width={6} x={60} y={90} />}
    </>
  );
}

export function Deer({ tones, mood, small }: CharacterDrawingProps) {
  const on = { tones, small };
  return (
    <>
      {LEFT_AND_RIGHT.map(({ side, mirror }) => (
        <g key={side} transform={mirror}>
          <Part
            {...on}
            d="M40 46C36 38 26 36 19 32C11 27 8 18 9 9C9 5 16 5 17 9C17 15 19 20 23 23C24 17 24 13 23 9C23 4 31 3 32 8C33 14 33 21 32 27C37 30 41 32 44 35C43 29 43 25 44 20C45 15 52 16 52 21C51 29 51 37 52 44Z"
            fill={HORN}
            shade={HORN_SHADE}
            move={pairMove(side)}
          />
          <Part
            {...on}
            d="M38 64C26 70 10 66 5 52C4 48 7 46 11 46C22 46 32 48 40 54Z"
            fill={tones.base}
            shade={tones.dark}
            move={pairMove(side)}
          >
            <path d="M34 60C26 62 18 59 14 53C22 52 29 54 36 58Z" fill={PINK} />
          </Part>
        </g>
      ))}
      <Part
        {...on}
        d="M60 36C82 36 94 48 92 66C91 78 86 84 83 94C80 107 71 114 60 114C49 114 40 107 37 94C34 84 29 78 28 66C26 48 38 36 60 36Z"
        fill={tones.base}
        shade={tones.dark}
      >
        <path d="M60 84C74 84 84 92 86 120H34C36 92 46 84 60 84Z" fill={MUZZLE.base} />
        {small ? null : (
          <g fill={tones.light}>
            <circle cx={60} cy={46} r={3.4} />
            <circle cx={50} cy={50} r={2.6} />
            <circle cx={70} cy={50} r={2.6} />
          </g>
        )}
      </Part>
      <Face mood={mood} mouth={false} ink={FACE_INK} gap={34} small={small} y={68} />
      <Nose y={small ? 96 : 91} w={small ? 12 : 8} h={small ? 10 : 6.5} />
      {small ? null : <Mouth ink={FACE_INK} mood={mood} width={5} x={60} y={102} />}
    </>
  );
}

export function Hedgehog({ tones, mood, small }: CharacterDrawingProps) {
  const on = { tones, small };
  return (
    <>
      <Part
        {...on}
        d={spikes({ cx: 60, cy: 60, rx: 55, ry: 54, count: small ? 13 : 17, depth: 0.8 })}
        fill={tones.base}
        shade={tones.dark}
      >
        <Crease
          small={small}
          color={tones.dark}
          d="M38 24l5 8M60 18v9M82 24l-5 8M22 42l8 5M98 42l-8 5"
        />
      </Part>
      {[27, 93].map(x => (
        <Part {...on} key={x} d={oval(x, 58, 9)} fill={PINK} shade={PINK} />
      ))}
      <Part
        {...on}
        d="M60 58C66 46 78 42 87 48C98 56 98 76 90 90C83 102 72 108 60 108C48 108 37 102 30 90C22 76 22 56 33 48C42 42 54 46 60 58Z"
        fill={MUZZLE.base}
        shade={MUZZLE.shade}
      />
      <Face brows={false} mood={mood} mouth={false} ink={FACE_INK} gap={32} small={small} y={70} />
      <Nose y={small ? 92 : 86} w={small ? 9 : 8} h={small ? 8 : 7} />
      {small ? null : <Mouth ink={FACE_INK} mood={mood} width={6} x={60} y={97} />}
    </>
  );
}

export function Parrot({ tones, mood, small }: CharacterDrawingProps) {
  const on = { tones, small };
  return (
    <>
      <Part
        {...on}
        d="M46 34C36 29 30 21 31 10C41 12 47 16 51 21C51 16 54 11 60 7C66 11 69 16 69 21C73 16 79 12 89 10C90 21 84 29 74 34Z"
        fill="#f7c33d"
        shade="#dc9a22"
      />
      <Part
        {...on}
        d="M60 24C90 24 106 44 106 70C106 97 87 114 60 114C33 114 14 97 14 70C14 44 30 24 60 24Z"
        fill={tones.base}
        shade={tones.dark}
      >
        <path d={`${oval(33, 64, 23, 26)}${oval(87, 64, 23, 26)}`} fill={MUZZLE.base} />
      </Part>
      <Face
        mood={mood}
        mouth={false}
        ink={FACE_INK}
        gap={small ? 50 : 56}
        size={small ? 0.9 : 1}
        small={small}
        y={64}
      />
      <Part
        {...on}
        d="M60 50C71 50 78 58 77 70C76 83 69 90 66 99C64 105 59 106 56 102C52 96 44 85 43 70C42 58 49 50 60 50Z"
        fill="#4c4450"
        shade="#35303a"
        move={{ x: -5, y: -4 }}
      />
      {small ? null : <path d="M53 60q5-3 11-2" {...fold(false, "#8b8294")} />}
    </>
  );
}
