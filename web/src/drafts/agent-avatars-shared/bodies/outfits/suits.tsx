/** Suits that change the whole shape of a person. */
import { Shape } from "../kit";
import { isDown } from "../pose";
import { DARK_STEEL, fixed, GOLD, INK, inside, line, STEEL, thin, WHITE } from "../ink";
import { CREAM, outfit } from "./outfit";

const BLACK = fixed("#5a5168");
const BRASS = fixed("#dba24a");
const LEAD = fixed("#7b7f8f");
const FLOAT = "#e4504f";
/** The air goes up to a float on the water. */
const HOSE = "M92 162Q46 162 40 122Q36 88 30 54";
const MIRROR = "matrix(-1 0 0 1 240 0)";

export const dino = outfit({
  id: "outfits/dino",
  name: "Dino suit",
  color: "#6bbf59",
  limbs: tones => ({ sleeve: tones, hand: tones, leg: tones, shoe: tones, arm: 20 }),
  behind: ({ tones }) => (
    <>
      <Shape d="M66 40L38 36L48 62L24 72L42 92L24 110L50 122L48 146L80 142Z" tones={GOLD} />
      <Shape d="M176 190L186 170L196 188L212 172L214 192L232 184L222 204Z" tones={GOLD} />
      <Shape
        d="M140 180Q178 204 210 192Q226 186 234 172Q240 214 200 220Q160 222 126 206Z"
        tones={tones}
      />
      <Shape
        d="M48 86Q48 24 78 16Q84-2 100 8Q110 12 120 12Q130 12 140 8Q156-2 162 16Q192 24 192 86Q190 156 120 160Q50 156 48 86Z"
        tones={tones}
      >
        <path
          d="M62 90Q62 30 120 26Q178 30 178 90Q176 150 120 152Q64 150 62 90Z"
          fill={tones.dark}
        />
      </Shape>
      {[90, 150].map(x => (
        <g key={x}>
          <circle cx={x} cy={13} fill={CREAM.base} r={8} stroke={INK} strokeWidth={4} />
          <circle cx={x + 1} cy={13} fill={INK} r={3.5} />
        </g>
      ))}
    </>
  ),
  torso: ({ tones }) => (
    <>
      <Shape
        d="M84 160Q88 144 120 144Q152 144 156 160L164 190Q164 211 120 211Q76 211 76 190Z"
        tones={tones}
      />
      <Shape d="M96 162Q120 152 144 162L148 190Q146 206 120 206Q94 206 92 190Z" tones={CREAM} />
      <path d="M94 191H146" {...thin} opacity={0.55} />
    </>
  ),
  collar: tones => tones,
});

export const astronaut = outfit({
  id: "outfits/astronaut",
  name: "Astronaut",
  color: "#ff9d4d",
  limbs: tones => ({ sleeve: WHITE, cuff: tones, hand: tones, leg: WHITE, shoe: tones, arm: 20 }),
  behind: ({ tones }) => (
    <>
      <Shape d="M62 150H178V192Q178 202 168 202H72Q62 202 62 192Z" tones={DARK_STEEL} />
      <path d="M66 170H174" {...line} stroke={tones.base} strokeWidth={6} />
    </>
  ),
  torso: ({ tones }) => (
    <>
      <Shape
        d="M84 160Q86 144 120 144Q154 144 156 160L162 192Q163 209 148 209H92Q77 209 78 192Z"
        tones={WHITE}
      />
      <path d="M84 198H156" {...line} strokeLinecap="butt" strokeWidth={14} />
      <path d="M82 198H158" {...line} stroke={tones.base} strokeLinecap="butt" strokeWidth={7} />
      <path d="M90 172V182M150 172V182" {...line} stroke={tones.base} strokeWidth={6} />
    </>
  ),
  neck: ({ pose, tones }) => (
    <>
      <g transform={pose === "sleep" ? "translate(-6 6)" : undefined}>
        <circle
          cx={120}
          cy={86}
          fill="#bfe6f2"
          fillOpacity={0.14}
          r={75}
          stroke={INK}
          strokeWidth={10}
        />
        <circle cx={120} cy={86} fill="none" r={75} stroke="#e8f4f8" strokeWidth={4.5} />
        <path
          d="M61 68Q70 40 96 28M58 86V82"
          {...line}
          opacity={0.9}
          stroke="#fff"
          strokeWidth={7}
        />
      </g>
      <Shape
        d="M78 144Q98 156 120 156Q142 156 162 144Q168 152 162 160Q144 169 120 169Q96 169 78 160Q72 152 78 144Z"
        move={{ x: -4, y: -4 }}
        tones={tones}
      />
    </>
  ),
});

export const bee = outfit({
  id: "outfits/bee",
  name: "Bee",
  color: "#f6c63f",
  limbs: () => ({ sleeve: BLACK, hand: BLACK, leg: BLACK, shoe: BLACK, arm: 11 }),
  behind: ({ pose }) => {
    const falls = isDown(pose);
    const wing = (
      <g transform={falls ? "rotate(-34 96 160)" : undefined}>
        <Shape d="M96 164Q70 200 40 196Q14 188 30 170Q50 156 96 160Z" tones={WHITE} />
        <Shape d="M98 162Q64 164 30 150Q-2 132 12 112Q32 96 62 118Q88 138 98 162Z" tones={CREAM} />
        <path d="M80 148Q56 134 34 128" {...thin} opacity={0.4} />
      </g>
    );
    return (
      <>
        {wing}
        <g transform={MIRROR}>{wing}</g>
      </>
    );
  },
  torso: ({ tones }) => (
    <Shape
      d="M120 142Q156 142 168 172Q174 196 152 210Q136 218 120 218Q104 218 88 210Q66 196 72 172Q84 142 120 142Z"
      tones={tones}
    >
      <path d="M60 192Q120 202 180 192V202Q120 212 60 202Z" fill={BLACK.dark} />
      <path d="M60 158Q120 168 180 158V166Q120 175 60 166Z" fill={BLACK.dark} />
    </Shape>
  ),
  neck: () => (
    <Shape
      d="M76 142Q74 132 86 134Q100 147 120 147Q140 147 154 134Q166 132 164 142Q174 148 164 156Q162 166 150 162Q144 172 134 165Q126 173 118 166Q108 173 102 164Q92 170 88 161Q76 164 76 154Q66 148 76 142Z"
      tones={CREAM}
    />
  ),
});

export const diver = outfit({
  id: "outfits/diver",
  name: "Deep diver",
  color: "#c9955c",
  limbs: tones => ({
    sleeve: tones,
    cuff: BRASS,
    hand: inside(tones),
    leg: tones,
    shoe: LEAD,
    arm: 22,
  }),
  behind: () => (
    <>
      <path d={HOSE} {...line} strokeWidth={17} />
      <path d={HOSE} {...line} stroke={STEEL.base} strokeWidth={8} />
      <path
        d={HOSE}
        {...line}
        stroke={STEEL.dark}
        strokeDasharray="3 9"
        strokeLinecap="butt"
        strokeWidth={8}
      />
      <circle cx={30} cy={38} fill={CREAM.base} r={17} stroke={INK} strokeWidth={5} />
      <path d="M15.5 38A14.5 14.5 0 0 1 44.5 38Z" fill={FLOAT} />
      <path d="M14 38H46" {...thin} />
    </>
  ),
  torso: ({ tones }) => (
    <>
      <Shape
        d="M80 162Q82 144 120 144Q158 144 160 162L168 192Q168 211 150 211H90Q72 211 72 192Z"
        tones={tones}
      />
      <path d="M78 199H162" {...line} strokeLinecap="butt" strokeWidth={14} />
      <path d="M76 199H164" {...line} stroke={BLACK.base} strokeLinecap="butt" strokeWidth={6} />
      {[92, 120, 148].map(x => (
        <rect
          fill={LEAD.base}
          height={18}
          key={x}
          rx={4}
          stroke={INK}
          strokeWidth={4}
          width={16}
          x={x - 8}
          y={190}
        />
      ))}
    </>
  ),
  neck: () => (
    <>
      <Shape
        d="M58 158Q56 140 84 138Q100 150 120 150Q140 150 156 138Q184 140 182 158Q180 170 160 168Q140 166 120 166Q100 166 80 168Q60 170 58 158Z"
        tones={BRASS}
      />
      <Shape
        d="M80 134Q98 147 120 147Q142 147 160 134Q166 142 160 149Q144 159 120 159Q96 159 80 149Q74 142 80 134Z"
        move={{ x: -4, y: -4 }}
        tones={GOLD}
      />
      {[68, 172].map(x => (
        <circle cx={x} cy={155} fill={CREAM.base} key={x} r={4.5} stroke={INK} strokeWidth={3.5} />
      ))}
    </>
  ),
});
