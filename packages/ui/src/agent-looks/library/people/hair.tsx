/** People that one knows by their hair. The color is the color of the band, the clips or the hair itself. */
import type { CharacterDrawingProps } from "../../contract";
import { Face, Part, Shine } from "../draw";
import { CREAM, FACE_INK, fold, outline } from "../strokes";
import { Crease, Head } from "./kit";
import { HAIR, peopleOn, SKIN } from "./skin";
import { lobes, oval } from "./paths";

/** Hair in a high bun, a wide band and round glasses. */
export function TopBun({ tones, mood, small }: CharacterDrawingProps) {
  const on = peopleOn({ tones, small });
  const lens = small ? { r: 17, half: 19 } : { r: 16, half: 17 };
  const y = small ? 77 : 75;
  return (
    <>
      <Part {...on} d={oval(60, 19, 17, 14)} fill={HAIR.brown.base} shade={HAIR.brown.shade}>
        <Crease small={small} color={HAIR.brown.shade} d="M50 24Q58 12 70 16" />
      </Part>
      <Head {...on} mood={mood} skin={SKIN.sand} y={y} drop={20} faceless />
      <path
        d={`${oval(60 - lens.half, y, lens.r)}${oval(60 + lens.half, y, lens.r)}`}
        {...outline(on.tones, small)}
        fill={CREAM}
        strokeWidth={small ? 6 : 4.5}
      />
      <Face
        brows={false}
        drop={20}
        gap={small ? 32 : 34}
        ink={FACE_INK}
        mood={mood}
        size={small ? 0.85 : 1}
        small={small}
        y={y}
      />
      <Part
        {...on}
        d="M17 76C9 46 26 28 60 28C94 28 111 46 103 76C96 72 92 64 90 56C72 58 48 58 30 56C28 64 24 72 17 76Z"
        fill={HAIR.brown.base}
        shade={HAIR.brown.shade}
      />
      <Part
        {...on}
        d="M20 48C28 28 44 22 60 22C76 22 92 28 100 48C101 54 95 57 91 53C84 42 72 37 60 37C48 37 36 42 29 53C25 57 19 54 20 48Z"
        fill={tones.base}
        shade={tones.dark}
        move={{ x: -3, y: -5 }}
      />
    </>
  );
}

/** Round natural hair with a band. */
export function Afro({ tones, mood, small }: CharacterDrawingProps) {
  const on = peopleOn({ tones, small });
  return (
    <>
      <Part
        {...on}
        d={lobes({ cx: 60, cy: 55, rx: 46, ry: 43, count: 11, swell: 1.3 })}
        fill={HAIR.black.base}
        shade={HAIR.black.shade}
      />
      <Head
        {...on}
        mood={mood}
        skin={SKIN.cocoa}
        y={small ? 82 : 79}
        drop={17}
        ears={false}
        narrow
      />
      <Part
        {...on}
        d="M18 56C26 38 40 30 60 30C80 30 94 38 102 56C103 62 98 66 94 62C84 52 73 48 60 48C47 48 36 52 26 62C22 66 17 62 18 56Z"
        fill={tones.base}
        shade={tones.dark}
        move={{ x: -3, y: -6 }}
      />
      {small ? null : (
        <>
          <circle
            cx={24}
            cy={98}
            r={6}
            fill={tones.base}
            {...outline(on.tones, small)}
            strokeWidth={4}
          />
          <circle
            cx={96}
            cy={98}
            r={6}
            fill={tones.base}
            {...outline(on.tones, small)}
            strokeWidth={4}
          />
        </>
      )}
      <Shine small={small} x={33} y={24} rx={8} ry={4} />
    </>
  );
}

const BRAID = { fill: HAIR.black.base, shade: HAIR.black.shade };

/** Two braids with ties. */
export function Braids({ tones, mood, small }: CharacterDrawingProps) {
  const on = peopleOn({ tones, small });

  return (
    <>
      <Head {...on} mood={mood} skin={SKIN.honey} y={small ? 77 : 75} ears={false} narrow />
      <Part
        {...on}
        {...BRAID}
        d="M22 76C8 40 28 10 60 10C92 10 112 40 98 76C90 66 74 54 60 36C46 54 30 66 22 76Z"
      >
        <Crease small={small} color={HAIR.black.shade} d="M60 12V32" />
      </Part>
      {[17, 103].map(x => (
        <g key={x}>
          <Part {...on} {...BRAID} d={oval(x, 70, 10, 10)} />
          <Part {...on} {...BRAID} d={oval(x, 85, 9.5, 9)} />
          <Part
            {...on}
            d={`M${x - 7} 100C${x - 9} 108 ${x - 6} 114 ${x} 116C${x + 6} 114 ${x + 9} 108 ${x + 7} 100Z`}
            {...BRAID}
          />
          <Part
            {...on}
            d={`M${x - 8} 92h16a3 3 0 0 1 3 3v5a3 3 0 0 1-3 3h-16a3 3 0 0 1-3-3v-5a3 3 0 0 1 3-3Z`}
            fill={tones.base}
            shade={tones.dark}
          />
        </g>
      ))}
      <Part
        {...on}
        d="M60 26C48 14 36 12 34 20C32 30 44 36 60 26C76 36 88 30 86 20C84 12 72 14 60 26Z"
        fill={tones.base}
        shade={tones.dark}
        move={{ x: -3, y: -4 }}
      />
    </>
  );
}

/** Short twists and large headphones. */
export function Headphones({ tones, mood, small }: CharacterDrawingProps) {
  const on = peopleOn({ tones, small });
  return (
    <>
      <Head brows={false} {...on} mood={mood} skin={SKIN.umber} y={small ? 80 : 76} ears={false} />
      <Part
        {...on}
        d={
          small
            ? "M20 62C16 38 32 22 60 22C88 22 104 38 100 62C90 52 76 50 60 50C44 50 30 52 20 62Z"
            : "M20 66C14 40 30 22 60 22C90 22 106 40 100 66C97 60 95 56 92 54C88 60 80 60 76 53C71 60 64 60 60 53C56 60 49 60 44 53C40 60 32 60 28 54C25 56 23 60 20 66Z"
        }
        fill={HAIR.black.base}
        shade={HAIR.black.shade}
      />
      <Part
        {...on}
        d="M10 62C8 26 30 7 60 7C90 7 112 26 110 62H98C98 34 82 20 60 20C38 20 22 34 22 62Z"
        fill={tones.light}
        shade={tones.base}
        move={{ x: -3, y: -4 }}
      />
      {[17, 103].map(x => (
        <Part
          {...on}
          key={x}
          d={`M${x - 2} 56h4c7 0 10 5 10 11v16c0 7-3 11-10 11h-4c-7 0-10-4-10-11v-16c0-6 3-11 10-11Z`}
          fill={tones.base}
          shade={tones.dark}
          move={{ x: -5, y: -4 }}
        />
      ))}
    </>
  );
}

/** Dyed hair in points, and shaved sides. */
export function Mohawk({ tones, mood, small }: CharacterDrawingProps) {
  const on = peopleOn({ tones, small });
  return (
    <>
      <Head {...on} mood={mood} skin={SKIN.peach} y={small ? 77 : 75}>
        <path
          d="M10 62C16 30 36 20 60 20S104 30 110 62C100 60 92 52 88 42H32C28 52 20 60 10 62Z"
          fill="#b98a72"
        />
      </Head>
      <Part
        {...on}
        d="M36 54C30 42 26 30 28 14C34 18 38 21 42 26C42 16 45 9 50 4C55 9 58 14 60 20C63 13 68 8 74 5C76 12 77 18 77 25C82 20 87 17 93 16C93 31 90 43 84 54C78 47 70 46 66 52C61 45 54 45 51 52C47 46 41 47 36 54Z"
        fill={tones.base}
        shade={tones.dark}
      >
        <Crease small={small} color={tones.dark} d="M42 28L46 42M60 22V40M77 28L73 42" />
      </Part>
      {small ? null : (
        <path d="M100 85a6 6 0 1 0 8 1" {...fold(small, on.tones.ink)} strokeWidth={3.5} />
      )}
    </>
  );
}

const LENSES = {
  full: "M24 64C36 62 50 63 55 69C57 80 51 89 43 89C33 89 27 80 24 64ZM96 64C84 62 70 63 65 69C63 80 69 89 77 89C87 89 93 80 96 64Z",
  small:
    "M22 64C34 61 50 62 54 68C56 82 50 91 42 91C31 91 25 81 22 64ZM98 64C86 61 70 62 66 68C64 82 70 91 78 91C89 91 95 81 98 64Z",
};

/** An older person with white curls and colored glasses. */
export function SilverCurls({ tones, mood, small }: CharacterDrawingProps) {
  const on = peopleOn({ tones, small });
  const y = 76;
  return (
    <>
      <Part
        {...on}
        d={lobes({ cx: 60, cy: 50, rx: 46, ry: 36, count: 9, swell: 1.2 })}
        fill={HAIR.silver.base}
        shade={HAIR.silver.shade}
      />
      <Head {...on} mood={mood} skin={SKIN.porcelain} y={y} ears={false} narrow faceless />
      <Part
        {...on}
        d="M20 64C16 42 34 28 60 28C86 28 104 42 100 64C95 61 91 56 89 50C82 57 74 56 70 48C62 57 52 56 48 48C43 57 34 57 31 51C29 57 25 61 20 64Z"
        fill={HAIR.silver.base}
        shade={HAIR.silver.shade}
      />
      <path
        d={LENSES[small ? "small" : "full"]}
        {...outline(on.tones, small)}
        fill={CREAM}
        strokeWidth={small ? 13 : 11}
      />
      <path
        d={LENSES[small ? "small" : "full"]}
        {...outline(tones, small)}
        fill={CREAM}
        stroke={tones.base}
        strokeWidth={small ? 7 : 4.5}
      />
      <Face
        brows={false}
        drop={22}
        gap={34}
        ink={FACE_INK}
        mood={mood}
        size={small ? 0.85 : 0.95}
        small={small}
        y={76}
      />
    </>
  );
}
