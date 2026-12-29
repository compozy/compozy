/** People with the hat or the tool of a trade. The color is the color of the hat or the tool. */
import type { CharacterDrawingProps } from "../../contract";
import { Mouth, Part, Shine } from "../draw";
import { FACE_INK } from "../strokes";
import { Crease, Head } from "./kit";
import { HAIR, peopleOn, SKIN } from "./skin";

/** An older person with a flat cap and a long beard. */
export function FlatCap({ tones, mood, small }: CharacterDrawingProps) {
  const on = peopleOn({ tones, small });
  return (
    <>
      <Head
        {...on}
        mood={mood}
        skin={SKIN.peach}
        y={small ? 66 : 65}
        cheeks={false}
        mouth={false}
      />
      <Part
        {...on}
        d="M17 66C20 78 30 82 42 78C50 74 56 77 60 80C64 77 70 74 78 78C90 82 100 78 103 66C109 88 100 104 84 109C78 116 66 117 60 113C54 117 42 116 36 109C20 104 11 88 17 66Z"
        fill={HAIR.silver.base}
        shade={HAIR.silver.shade}
      >
        <Crease
          small={small}
          color={HAIR.silver.shade}
          d="M34 90Q36 100 44 104M86 90Q84 100 76 104"
        />
      </Part>
      {small ? null : <Mouth ink={FACE_INK} mood={mood} width={8} x={60} y={91} />}
      <Part
        {...on}
        d="M12 44C10 20 34 7 62 7C92 7 112 22 108 44C104 50 96 48 92 46H28C24 48 16 50 12 44Z"
        fill={tones.base}
        shade={tones.dark}
      >
        <Crease small={small} color={tones.dark} d="M60 8Q40 20 34 42M62 8Q82 20 88 42" />
      </Part>
      <Part
        {...on}
        d="M28 42Q60 28 92 42C99 45 98 54 90 53Q60 42 30 53C22 54 21 45 28 42Z"
        fill={tones.light}
        shade={tones.base}
        move={{ x: 0, y: -4 }}
      />
    </>
  );
}

/** A cap to one side and a ponytail. */
export function BallCap({ tones, mood, small }: CharacterDrawingProps) {
  const on = peopleOn({ tones, small });
  return (
    <>
      <Part
        {...on}
        d="M84 40C104 32 118 48 116 70C115 90 108 102 97 110C95 100 94 80 84 66Z"
        fill={HAIR.ginger.base}
        shade={HAIR.ginger.shade}
      />
      <Head
        brows={false}
        {...on}
        mood={mood}
        skin={SKIN.porcelain}
        y={small ? 83 : 78}
        narrow
        ears={false}
      >
        {small ? null : (
          <g fill={HAIR.ginger.base}>
            <circle cx={40} cy={89} r={1.9} />
            <circle cx={46} cy={93} r={1.9} />
            <circle cx={74} cy={93} r={1.9} />
            <circle cx={80} cy={89} r={1.9} />
          </g>
        )}
      </Head>
      <Part
        {...on}
        d="M22 58C17 72 19 86 25 94C31 86 33 72 32 56ZM98 58C102 72 101 86 95 94C89 86 87 72 88 56Z"
        fill={HAIR.ginger.base}
        shade={HAIR.ginger.shade}
      />
      <Part
        {...on}
        d="M18 58C16 26 34 11 60 11C86 11 104 26 102 58C84 50 60 48 18 58Z"
        fill={tones.base}
        shade={tones.dark}
      >
        <Crease small={small} color={tones.dark} d="M60 12Q46 28 46 54M60 12Q80 26 84 52" />
      </Part>
      <Part
        {...on}
        d="M64 47C46 38 18 40 6 54C1 61 6 67 14 66C32 62 50 62 66 59C73 57 72 50 64 47Z"
        fill={tones.light}
        shade={tones.base}
        move={{ x: -2, y: -6 }}
      />
      <Shine small={small} x={36} y={27} />
    </>
  );
}

/** A builder with a hard hat. */
export function HardHat({ tones, mood, small }: CharacterDrawingProps) {
  const on = peopleOn({ tones, small });
  return (
    <>
      <Head brows={false} {...on} mood={mood} skin={SKIN.umber} y={small ? 87 : 80} drop={17} />
      <Part
        {...on}
        d="M18 58C16 68 17 76 20 82C26 78 28 70 28 58ZM102 58C104 68 103 76 100 82C94 78 92 70 92 58Z"
        fill={HAIR.black.base}
        shade={HAIR.black.shade}
      />
      <Part
        {...on}
        d="M20 54C18 26 36 13 60 13C84 13 102 26 100 54Z"
        fill={tones.base}
        shade={tones.dark}
      >
        <Crease small={small} color={tones.dark} d="M38 22Q32 34 32 50M82 22Q88 34 88 50" />
      </Part>
      <Part
        {...on}
        d="M52 48V13C52 8 55 6 60 6C65 6 68 8 68 13V48Z"
        fill={tones.light}
        shade={tones.base}
        move={{ x: -4, y: 0 }}
      />
      <Part
        {...on}
        d="M14 49Q60 40 106 49C115 51 115 64 105 63Q60 54 15 63C5 64 5 51 14 49Z"
        fill={tones.light}
        shade={tones.base}
        move={{ x: 0, y: -5 }}
      />
    </>
  );
}

/** A cook with a tall hat and a moustache. */
export function Chef({ tones, mood, small }: CharacterDrawingProps) {
  const on = peopleOn({ tones, small });
  return (
    <>
      <Head {...on} mood={mood} skin={SKIN.sand} y={small ? 77 : 74} drop={27} />
      <Part
        {...on}
        d="M18 56C16 68 17 76 21 82C27 77 28 68 28 56ZM102 56C104 68 103 76 99 82C93 77 92 68 92 56Z"
        fill={HAIR.brown.base}
        shade={HAIR.brown.shade}
      />
      <Part
        {...on}
        d="M26 46C6 46 0 20 22 15C28 2 50 0 60 8C70 0 92 2 98 15C120 20 114 46 94 46Z"
        fill={tones.base}
        shade={tones.dark}
      >
        <Crease small={small} color={tones.dark} d="M44 24Q42 34 45 44M76 24Q78 34 75 44" />
      </Part>
      <Part
        {...on}
        d="M24 41H96V56C96 60 94 62 90 61Q60 55 30 61C26 62 24 60 24 56Z"
        fill={tones.light}
        shade={tones.base}
        move={{ x: -6, y: -4 }}
      />
      <Part
        {...on}
        d={
          small
            ? "M60 97C52 92 42 97 35 92C36 104 52 106 60 102C68 106 84 104 85 92C78 97 68 92 60 97Z"
            : "M60 89C52 84 44 88 35 84C34 95 50 99 60 94C70 99 86 95 85 84C76 88 68 84 60 89Z"
        }
        fill={HAIR.brown.base}
        shade={HAIR.brown.shade}
        move={{ x: -3, y: -3 }}
      />
    </>
  );
}
