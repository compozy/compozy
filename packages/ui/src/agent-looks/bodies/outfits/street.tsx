/** Clothes of each day. */
import { Shape } from "../kit";
import { fixed, GOLD, INK, inside, line, STEEL, thin, WHITE } from "../ink";
import { BOOT, CREAM, NAVY, outfit, RED, TORSO } from "./outfit";

const STRIPE = "#fff3df";
const KHAKI = fixed("#b9a27c");
const WHEEL = "#fff3df";

export const hoodie = outfit({
  id: "outfits/hoodie",
  name: "Hoodie",
  color: "#f0795b",
  limbs: tones => ({ sleeve: tones, cuff: inside(tones), leg: NAVY, shoe: WHITE, arm: 20 }),
  behind: ({ tones }) => (
    <Shape
      d="M56 146Q50 112 120 108Q190 112 184 146Q178 172 120 172Q62 172 56 146Z"
      tones={tones}
    />
  ),
  torso: ({ tones }) => (
    <>
      <Shape
        d="M82 162Q84 144 120 144Q156 144 158 162L164 192Q166 209 150 209H90Q74 209 76 192Z"
        tones={tones}
      >
        <path d="M70 200H170V212H70Z" fill={tones.dark} />
      </Shape>
      <path d="M78 201H162" {...thin} />
      <path d="M96 200L101 190Q103 186 108 186H132Q137 186 139 190L144 200" {...thin} />
    </>
  ),
  neck: ({ tones }) => (
    <>
      <Shape
        d="M74 138Q82 130 90 139Q100 150 120 150Q140 150 150 139Q158 130 166 138Q174 150 160 160Q146 169 120 169Q94 169 80 160Q66 150 74 138Z"
        tones={tones}
      />
      <path d="M100 164V184M140 164V179" {...line} strokeWidth={9} />
      <path d="M100 164V184M140 164V179" {...line} stroke={STRIPE} strokeWidth={4} />
    </>
  ),
});

export const overalls = outfit({
  id: "outfits/overalls",
  name: "Overalls",
  color: "#5b7fc4",
  limbs: tones => ({ sleeve: GOLD, cuff: CREAM, leg: tones, shoe: BOOT }),
  torso: ({ pose, tones }) => (
    <>
      <Shape d={TORSO} tones={GOLD}>
        <path d="M80 163H160M80 178H160" stroke={STRIPE} strokeWidth={6} />
      </Shape>
      <path d="M100 172L92 150M140 172L148 150" {...line} strokeWidth={15} />
      <path d="M100 172L92 150M140 172L148 150" {...line} stroke={tones.base} strokeWidth={6} />
      <Shape
        d={
          pose === "failed" || pose === "sleep"
            ? "M96 166H144V186L162 192Q164 210 148 210H92Q76 210 78 192L96 186Z"
            : "M96 166H144V186L160 191L166 211H127L120 204L113 211H74L80 191L96 186Z"
        }
        tones={tones}
      />
      <path d="M86 196Q92 204 100 200M154 196Q148 204 140 200" {...thin} />
      <circle cx={101} cy={172} fill={GOLD.base} r={4.5} stroke={INK} strokeWidth={3} />
      <circle cx={139} cy={172} fill={GOLD.base} r={4.5} stroke={INK} strokeWidth={3} />
    </>
  ),
  neck: () => (
    <>
      <Shape d="M126 158L150 172L138 178L122 164Z" tones={RED} />
      <Shape
        d="M84 140Q98 149 120 149Q142 149 156 140Q162 150 152 156Q138 166 120 166Q102 166 88 156Q78 150 84 140Z"
        move={{ x: -4, y: -4 }}
        tones={RED}
      />
      <path
        d="M94 152l3 1M108 157l3 0M132 156l3-1M146 150l2-1"
        {...line}
        stroke={STRIPE}
        strokeWidth={4}
      />
    </>
  ),
});

const BOARD_HEIGHT = 17;
const DECK = "M26 198Q38 211 56 212H184Q202 211 214 198";

export const skater = outfit({
  id: "outfits/skater",
  name: "Skater",
  color: "#ee6f9e",
  lift: BOARD_HEIGHT,
  limbs: tones => ({ sleeve: STEEL, cuff: tones, leg: KHAKI, shoe: RED }),
  ground: () => (
    <>
      {[70, 170].map(x => (
        <g key={x}>
          <path d={`M${x - 9} 214H${x + 9}L${x} 224Z`} {...line} fill={STEEL.base} />
          <circle cx={x} cy={226} fill={WHEEL} r={10} stroke={INK} strokeWidth={5} />
        </g>
      ))}
      <path d={DECK} {...line} strokeWidth={18} />
      <path d={DECK} {...line} stroke={GOLD.base} strokeWidth={8} />
    </>
  ),
  torso: ({ pose, tones }) => (
    <>
      {pose === "failed" || pose === "sleep" ? null : (
        <Shape d="M86 190H154L162 210H125L120 203L115 210H78Z" tones={KHAKI} />
      )}
      <Shape
        d="M84 158Q88 144 120 144Q152 144 156 158L178 170L168 188L156 182L159 199H81L84 182L72 188L62 170Z"
        tones={tones}
      >
        <path d="M60 188H180V194H60Z" fill={STRIPE} />
      </Shape>
      <path d="M84 162L84 182M156 162L156 182" {...thin} />
    </>
  ),
  collar: () => CREAM,
});
