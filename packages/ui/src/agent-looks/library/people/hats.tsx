/** People with a hat, a hood or a cloth on the head. The color is the color of that cloth. */
import type { CharacterDrawingProps } from "../../contract";
import { Face, Mouth, Part, Shine } from "../draw";
import { FACE_INK, fold } from "../strokes";
import { Crease, Head } from "./kit";
import { HAIR, peopleOn, SKIN } from "./skin";
import { lobes } from "./paths";

const TASSEL = { base: "#f6c445", shade: "#d79c2c" };
/** A mouth on dark hair. */
const BEARD_LINE = "#f6cfa6";

/** The flat board makes a silhouette that no other head has. The tassel hangs beside the face. */
export function Graduate({ tones, mood, small }: CharacterDrawingProps) {
  const on = peopleOn({ tones, small });
  return (
    <>
      <Part
        {...on}
        d="M24 44C12 58 16 70 11 82C7 92 13 97 11 104C10 110 16 112 24 112H96C104 112 110 110 109 104C107 97 113 92 109 82C104 70 108 58 96 44Z"
        fill={HAIR.ginger.base}
        shade={HAIR.ginger.shade}
      />
      <Head
        {...on}
        brows={false}
        drop={17}
        ears={false}
        mood={mood}
        narrow
        skin={SKIN.sand}
        y={small ? 82 : 78}
      />
      <Part
        {...on}
        d="M22 42H98C102 56 101 70 97 82C93 76 90 70 88 62C76 64 62 62 50 56C44 62 36 65 31 66C30 72 27 78 23 82C19 70 18 56 22 42Z"
        fill={HAIR.ginger.base}
        shade={HAIR.ginger.shade}
        move={{ x: -4, y: -5 }}
      />
      <Part {...on} d="M25 28V46C34 55 86 55 95 46V28Z" fill={tones.dark} shade={tones.dark} />
      <Part
        {...on}
        d="M60 6L115 25C117 26 117 28 115 29L60 47L5 29C3 28 3 26 5 25Z"
        fill={tones.base}
        shade={tones.dark}
        move={{ x: 0, y: -5 }}
      />
      <path
        d={small ? "M62 26L104 34V52" : "M60 26Q88 27 103 34V54"}
        {...fold(small, on.tones.ink)}
        strokeWidth={small ? 0 : 9}
      />
      <path
        d={small ? "M62 26L104 34V52" : "M60 26Q88 27 103 34V54"}
        {...fold(small, TASSEL.base)}
      />
      <Part
        {...on}
        d={small ? "M94 50H112V72H94Z" : "M97 52H109L112 72H94Z"}
        fill={TASSEL.base}
        shade={TASSEL.shade}
      />
      <Shine small={small} turn={-18} x={36} y={24} />
    </>
  );
}

/** A child with a knitted cap. */
export function Beanie({ tones, mood, small }: CharacterDrawingProps) {
  const on = peopleOn({ tones, small });
  return (
    <>
      <Head {...on} mood={mood} skin={SKIN.porcelain} y={small ? 87 : 81} drop={16}>
        {small ? null : (
          <g fill={SKIN.porcelain.cheek}>
            <circle cx={52} cy={89} r={1.8} />
            <circle cx={60} cy={91} r={1.8} />
            <circle cx={68} cy={89} r={1.8} />
          </g>
        )}
      </Head>
      <Part
        {...on}
        d="M18 62C22 72 20 80 14 84C10 76 10 66 14 58ZM102 62C98 72 100 80 106 84C110 76 110 66 106 58Z"
        fill={HAIR.blond.base}
        shade={HAIR.blond.shade}
      />
      <Part
        {...on}
        d={lobes({ cx: 60, cy: 16, rx: 9, ry: 8, count: 7 })}
        fill={tones.light}
        shade={tones.base}
      />
      <Part
        {...on}
        d="M16 56C14 34 32 22 60 22C88 22 106 34 104 56Z"
        fill={tones.base}
        shade={tones.dark}
      >
        <Crease
          small={small}
          color={tones.dark}
          d="M44 24Q36 38 36 54M60 22V54M76 24Q84 38 84 54"
        />
      </Part>
      <Part
        {...on}
        d="M20 46H100C107 46 110 50 110 57C110 64 107 68 100 68H20C13 68 10 64 10 57C10 50 13 46 20 46Z"
        fill={tones.light}
        shade={tones.base}
        move={{ x: 0, y: -6 }}
      >
        <Crease
          small={small}
          color={tones.base}
          d="M28 50V60M44 50V60M60 50V60M76 50V60M92 50V60"
        />
      </Part>
    </>
  );
}

/** A headscarf that falls on the shoulders. */
export function Headscarf({ tones, mood, small }: CharacterDrawingProps) {
  const on = peopleOn({ tones, small });
  return (
    <>
      <Part
        {...on}
        d="M60 6C90 6 105 28 105 58C105 80 114 92 112 108C96 117 24 117 8 108C6 92 15 80 15 58C15 28 30 6 60 6Z"
        fill={tones.base}
        shade={tones.dark}
      >
        <Crease small={small} color={tones.dark} d="M22 88Q48 116 92 96M16 100Q34 112 54 113" />
      </Part>
      <Part
        {...on}
        d="M60 28C80 28 91 42 91 61C91 82 78 98 60 98C42 98 29 82 29 61C29 42 40 28 60 28Z"
        fill={SKIN.honey.base}
        shade={SKIN.honey.shade}
      >
        <path d="M26 46Q60 22 94 46V20H26Z" fill={tones.light} />
        <path d="M26 46Q60 22 94 46" {...fold(small, on.tones.ink)} />
      </Part>
      {small ? null : (
        <g fill={SKIN.honey.cheek} opacity={0.6}>
          <ellipse cx={38} cy={75} rx={6} ry={4} />
          <ellipse cx={82} cy={75} rx={6} ry={4} />
        </g>
      )}
      <Face
        drop={18}
        gap={28}
        size={small ? 0.95 : 1}
        ink={FACE_INK}
        mood={mood}
        small={small}
        y={63}
      />
      <Shine small={small} x={34} y={26} />
    </>
  );
}

/** Cloth wrapped in even folds, and a short beard. */
export function Turban({ tones, mood, small }: CharacterDrawingProps) {
  const on = peopleOn({ tones, small });
  return (
    <>
      <Head
        brows={false}
        {...on}
        mood={mood}
        skin={SKIN.honey}
        y={small ? 72 : 71}
        cheeks={false}
        mouth={false}
      />
      <Part
        {...on}
        d={
          small
            ? "M18 80C24 88 32 92 42 89C50 86 54 87 60 89C66 87 70 86 78 89C88 92 96 88 102 80C104 100 86 115 60 115C34 115 16 100 18 80Z"
            : "M18 72C22 82 30 86 40 82C48 78 54 80 60 83C66 80 72 78 80 82C90 86 98 82 102 72C106 98 86 115 60 115C34 115 14 98 18 72Z"
        }
        fill={HAIR.black.base}
        shade={HAIR.black.shade}
      />
      {small ? null : <Mouth ink={BEARD_LINE} mood={mood} x={60} y={95} />}
      <Part
        {...on}
        d="M12 57C2 30 28 5 60 5C92 5 118 30 108 57C98 60 82 48 60 44C38 48 22 60 12 57Z"
        fill={tones.base}
        shade={tones.dark}
      >
        <Crease
          small={small}
          color={tones.dark}
          d="M14 48Q46 40 76 8M12 34Q36 32 58 6M106 48Q84 42 66 26M108 34Q96 32 82 16"
        />
      </Part>
      <Part
        {...on}
        d="M60 27C68 33 72 39 74 47C70 45 65 44 60 44C55 44 50 45 46 47C48 39 52 33 60 27Z"
        fill={tones.light}
        shade={tones.base}
        move={{ x: -4, y: 0 }}
      />
    </>
  );
}

/** A child in a raincoat hood. */
export function Hood({ tones, mood, small }: CharacterDrawingProps) {
  const on = peopleOn({ tones, small });
  return (
    <>
      <Part
        {...on}
        d="M66 4C74 14 82 18 92 28C106 42 112 62 108 88C106 100 100 109 92 114H28C20 109 14 100 12 88C8 62 14 42 30 28C42 18 56 14 66 4Z"
        fill={tones.base}
        shade={tones.dark}
      />
      <Part
        {...on}
        d="M60 32C82 32 95 48 95 70C95 92 81 107 60 107C39 107 25 92 25 70C25 48 38 32 60 32Z"
        fill={SKIN.sand.base}
        shade={SKIN.sand.shade}
      >
        <path
          d="M20 72C18 40 40 26 60 26S102 40 100 72C94 68 90 62 88 56C76 62 62 58 54 48C48 58 36 64 28 62Z"
          fill={HAIR.brown.base}
        />
        <path d="M28 62C36 64 48 58 54 48C62 58 76 62 88 56" {...fold(small, on.tones.ink)} />
      </Part>
      {small ? null : (
        <g fill={SKIN.sand.cheek} opacity={0.6}>
          <ellipse cx={37} cy={87} rx={6} ry={4} />
          <ellipse cx={83} cy={87} rx={6} ry={4} />
        </g>
      )}
      <Face brows={false} drop={17} gap={30} ink={FACE_INK} mood={mood} small={small} y={75} />
      <Shine small={small} x={31} y={40} />
    </>
  );
}

/** A beret to one side, and straight hair to the chin. */
export function Beret({ tones, mood, small }: CharacterDrawingProps) {
  const on = peopleOn({ tones, small });
  return (
    <>
      <Part
        {...on}
        d="M18 46C8 62 6 86 10 104C10 108 14 109 18 109H102C106 109 110 108 110 104C114 86 112 62 102 46Z"
        fill={HAIR.black.base}
        shade={HAIR.black.shade}
      />
      <Head
        brows={false}
        {...on}
        mood={mood}
        skin={SKIN.porcelain}
        y={small ? 82 : 79}
        drop={16}
        ears={false}
        narrow
      />
      <Part
        {...on}
        d="M17 40H103C107 58 108 78 105 96C98 90 95 78 95 60C74 56 46 56 25 60C25 78 22 90 15 96C12 78 13 58 17 40Z"
        fill={HAIR.black.base}
        shade={HAIR.black.shade}
        move={{ x: -4, y: -5 }}
      />
      <Part
        {...on}
        d="M66 14C65 9 67 5 71 5C75 5 76 9 74 14Z"
        fill={tones.dark}
        shade={tones.dark}
      />
      <Part
        {...on}
        d="M10 46C2 36 14 20 40 14C70 7 106 11 114 28C118 41 104 48 88 46C66 43 44 44 28 49C20 51 14 50 10 46Z"
        fill={tones.base}
        shade={tones.dark}
      />
      <Shine small={small} x={38} y={27} rx={11} />
    </>
  );
}
