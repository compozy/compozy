/** Clothes from stories. */
import { Shape } from "../kit";
import { isDown } from "../pose";
import { DARK_STEEL, DENIM, fixed, GOLD, INK, inside, line, STEEL, thin, WOOD } from "../ink";
import { BOOT, CREAM, NAVY, outfit, RED, TORSO } from "./outfit";

const STAR = "l4 8 9 1-6.5 6 1.5 9-8-4.5-8 4.5 1.5-9-6.5-6 9-1z";

export const hero = outfit({
  id: "outfits/hero",
  name: "Hero",
  color: "#e4504f",
  limbs: tones => ({ sleeve: DENIM, cuff: tones, hand: tones, leg: DENIM, shoe: tones }),
  behind: ({ pose, tones }) => (
    <Shape
      d={
        isDown(pose)
          ? "M84 146Q44 172 30 206Q52 200 66 209Q92 200 120 209Q148 200 174 209Q188 200 210 206Q196 172 156 146Z"
          : "M84 146Q42 170 20 214Q42 206 56 218Q80 208 100 216Q120 208 140 216Q160 208 184 218Q198 206 220 214Q198 170 156 146Z"
      }
      tones={tones}
    />
  ),
  torso: ({ tones }) => (
    <>
      <Shape d={TORSO} tones={DENIM}>
        <path d="M78 198H162V212H78Z" fill={tones.base} />
      </Shape>
      <path d="M85 195H155" {...line} strokeLinecap="butt" strokeWidth={14} />
      <path d="M85 195H155" {...line} stroke={GOLD.base} strokeLinecap="butt" strokeWidth={6} />
      <rect
        fill={GOLD.base}
        height={14}
        rx={4}
        stroke={INK}
        strokeWidth={4}
        width={20}
        x={110}
        y={188}
      />
    </>
  ),
  neck: ({ tones }) => (
    <Shape
      d="M70 134Q82 134 92 143Q104 150 120 150Q136 150 148 143Q158 134 170 134Q172 152 158 162Q142 160 130 168H110Q98 160 82 162Q68 152 70 134Z"
      tones={tones}
    />
  ),
});

export const wizard = outfit({
  id: "outfits/wizard",
  name: "Wizard",
  color: "#7d63d8",
  limbs: tones => ({ sleeve: tones, cuff: GOLD, leg: NAVY, shoe: BOOT, arm: 23 }),
  ground: ({ pose }) => {
    const lies = pose === "failed";
    return (
      <g transform={lies ? "translate(2 242) rotate(-79)" : undefined}>
        <path d="M76 224L40 84" {...line} strokeWidth={15} />
        <path d="M76 224L40 84" {...line} stroke={WOOD.base} strokeWidth={6} />
        <path
          d="M34 52l6 12 13 2-9.5 9 2 13-11.5-6-11.5 6 2-13-9.5-9 13-2z"
          {...line}
          fill={GOLD.base}
        />
      </g>
    );
  },
  torso: ({ pose, tones }) => (
    <>
      <Shape
        d={
          isDown(pose)
            ? "M88 156Q92 144 120 144Q148 144 152 156L180 198Q184 210 170 210H70Q56 210 60 198Z"
            : "M88 156Q92 144 120 144Q148 144 152 156L176 212Q178 221 168 221Q144 216 120 222Q96 216 72 221Q62 221 64 212Z"
        }
        tones={tones}
      >
        <path d="M112 140H128L140 226H100Z" fill={tones.dark} />
      </Shape>
      <path d="M112 160L102 214M128 160L138 214" {...thin} />
      <path d={`M84 184${STAR}M156 190${STAR}`} fill={GOLD.base} />
    </>
  ),
  neck: () => (
    <Shape
      d="M76 136Q90 148 120 149Q150 148 164 136Q174 146 170 160Q160 156 146 160Q134 160 120 170Q106 160 94 160Q80 156 70 160Q66 146 76 136Z"
      tones={GOLD}
    />
  ),
});

export const knight = outfit({
  id: "outfits/knight",
  name: "Knight",
  color: "#4f9e8f",
  limbs: () => ({
    sleeve: STEEL,
    cuff: DARK_STEEL,
    hand: DARK_STEEL,
    leg: STEEL,
    shoe: DARK_STEEL,
  }),
  ground: ({ tones }) => (
    <Shape d="M18 154Q38 156 48 146Q58 156 78 154Q82 200 48 224Q14 200 18 154Z" tones={tones}>
      <path d="M48 140V226M14 180H82" stroke={CREAM.base} strokeWidth={10} />
    </Shape>
  ),
  torso: ({ tones }) => (
    <>
      <Shape d={TORSO} tones={STEEL} />
      <Shape d="M102 150H138V213L129 207L120 215L111 207L102 213Z" tones={tones} />
      <path d="M84 194H156" {...line} strokeLinecap="butt" strokeWidth={13} />
      <path d="M84 194H156" {...line} stroke={BOOT.base} strokeLinecap="butt" strokeWidth={5} />
    </>
  ),
  neck: () => (
    <>
      {[undefined, "matrix(-1 0 0 1 240 0)"].map(side => (
        <g key={side ?? "left"} transform={side}>
          <Shape d="M58 172Q54 144 82 142Q102 144 100 164Q80 178 58 172Z" tones={STEEL} />
          <path d="M62 163Q80 166 97 155" {...thin} />
        </g>
      ))}
      <Shape
        d="M84 136Q100 149 120 149Q140 149 156 136L158 152Q142 165 120 165Q98 165 82 152Z"
        move={{ x: -4, y: -4 }}
        tones={STEEL}
      />
    </>
  ),
});

export const ninja = outfit({
  id: "outfits/ninja",
  name: "Ninja",
  color: "#666f9c",
  limbs: tones => ({
    sleeve: tones,
    cuff: CREAM,
    hand: tones,
    leg: tones,
    shoe: inside(tones),
    arm: 15,
  }),
  behind: () => (
    <>
      <path d="M52 206L190 126" {...line} strokeWidth={17} />
      <path d="M52 206L190 126" {...line} stroke={DARK_STEEL.base} strokeWidth={7} />
      <path d="M186 128L216 111" {...line} strokeWidth={17} />
      <path
        d="M186 128L216 111"
        {...line}
        stroke={CREAM.base}
        strokeDasharray="7 6"
        strokeLinecap="butt"
        strokeWidth={7}
      />
      <path d="M182 118L194 139" {...line} strokeWidth={13} />
      <path d="M182 118L194 139" {...line} stroke={GOLD.base} strokeWidth={4} />
      <Shape
        d="M96 146Q66 134 44 146Q28 154 10 142Q20 170 46 166Q72 162 96 164Z"
        tones={inside(RED)}
      />
      <Shape d="M96 144Q70 112 42 118Q28 122 18 108Q18 138 44 142Q70 146 94 160Z" tones={RED} />
    </>
  ),
  torso: ({ tones }) => (
    <>
      <Shape
        d="M90 158Q94 144 120 144Q146 144 150 158L148 194Q150 209 138 209H102Q90 209 92 194Z"
        tones={tones}
      />
      <path d="M94 164L112 186M146 164L128 186" {...thin} />
      <path d="M94 194H146" {...line} strokeLinecap="butt" strokeWidth={17} />
      <path d="M94 194H146" {...line} stroke={RED.base} strokeLinecap="butt" strokeWidth={9} />
      <Shape d="M126 194L144 214L132 218L118 198Z" tones={RED} />
    </>
  ),
  neck: () => (
    <>
      <Shape
        d="M80 134Q96 146 120 146Q144 146 160 134Q170 146 160 156Q144 168 120 168Q96 168 80 156Q70 146 80 134Z"
        tones={RED}
      />
      <path d="M92 153Q106 160 122 159" {...thin} />
    </>
  ),
});

const ERMINE = fixed("#fbf6ea");
const TICK = "l3 9h-6z";

export const king = outfit({
  id: "outfits/king",
  name: "King",
  color: "#b8487f",
  limbs: tones => ({ sleeve: tones, cuff: ERMINE, hand: CREAM, leg: CREAM, shoe: GOLD, arm: 21 }),
  behind: ({ pose, tones }) => (
    <Shape
      d={
        isDown(pose)
          ? "M80 150Q36 168 16 196Q8 210 24 210H216Q232 210 224 196Q204 168 160 150Z"
          : "M80 150Q44 168 24 210Q18 227 34 227H206Q222 227 216 210Q196 168 160 150Z"
      }
      tones={tones}
    >
      <path
        d={isDown(pose) ? "M0 198H240V214H0Z" : "M0 212H240V230H0Z"}
        fill={ERMINE.base}
        stroke={INK}
        strokeWidth={4}
      />
      <path
        d={[36, 60, 180, 204].map(x => `M${x} ${isDown(pose) ? 200 : 216}${TICK}`).join("")}
        fill={INK}
      />
    </Shape>
  ),
  torso: ({ tones }) => (
    <>
      <Shape d={TORSO} tones={CREAM} />
      <Shape d="M84 152L104 150L94 209H88Q80 209 81 196Z" tones={tones} />
      <Shape d="M156 152L136 150L146 209H152Q160 209 159 196Z" tones={tones} />
      <path d="M96 199H144" {...line} strokeLinecap="butt" strokeWidth={13} />
      <path d="M95 199H145" {...line} stroke={GOLD.base} strokeLinecap="butt" strokeWidth={5} />
    </>
  ),
  neck: () => (
    <Shape
      d="M64 140Q74 126 88 137Q102 147 120 147Q138 147 152 137Q166 126 176 140Q186 156 172 167Q160 173 148 164Q134 168 120 163Q106 168 92 164Q80 173 68 167Q54 156 64 140Z"
      tones={ERMINE}
    >
      <path
        d={`M74 149${TICK}M92 150${TICK}M110 151${TICK}M130 151${TICK}M148 150${TICK}M166 149${TICK}`}
        fill={INK}
      />
    </Shape>
  ),
});
