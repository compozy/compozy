/** Rides that float. */
import type { BodyPose, BodyDrawingProps } from "../contract";
import { Limb, Shape } from "../kit";
import { DARK_STEEL, fixed, GOLD, INK, line, STEEL, thin, WHITE } from "../ink";
import { Arm, Crack, Desk, Light, Mirror, Placed, Plaster, Smoke, Wheel } from "./parts";
import { inPose } from "./poses";
import { HOLE, WATER } from "./colors";
import { DUCK_LAPTOP, DUCK_PLACE, SUB_LAPTOP, SUB_PLACE } from "./places";

const BEAK = fixed("#f08a3c");

const HULL = "M30 160Q38 170 106 172Q152 172 160 158";
const TAIL_END = "Q204 166 194 190Q184 224 106 224Q32 224 30 160Z";
const DUCK_HULL = `${HULL}Q164 148 160 136Q158 110 180 108Q202 110 202 132Q202 144 196 152${TAIL_END}`;
/** The air is out of the neck. */
const FLAT_DUCK = `${HULL}Q168 146 184 146Q206 148 206 168Q206 182 192 188Q184 224 106 224Q32 224 30 160Z`;

export function DuckBack({ pose, tones }: BodyDrawingProps) {
  return (
    <Placed place={inPose(DUCK_PLACE, pose)}>
      <Shape d="M32 172Q14 154 26 142Q42 144 52 160Z" tones={tones} />
      <path
        d="M30 164Q36 148 104 146Q162 148 166 164Q160 178 104 178Q36 176 30 164Z"
        fill={tones.dark}
        stroke={INK}
        strokeWidth={5}
      />
    </Placed>
  );
}

export function DuckFront({ pose, tones }: BodyDrawingProps) {
  return (
    <>
      <Placed place={inPose(DUCK_PLACE, pose)}>
        <DuckBeak pose={pose} />
        <Shape d={pose === "failed" ? FLAT_DUCK : DUCK_HULL} tones={tones} />
        <DuckEye pose={pose} />
        <path d="M50 186Q64 206 92 198" {...thin} strokeWidth={4} />
        {pose === "failed" ? <Plaster turn={10} x={152} y={196} /> : null}
        <Mirror>
          <Arm
            ask={{ x: 198, y: 100 }}
            done={{ x: 200, y: 142 }}
            from={{ x: 184, y: 180 }}
            pose={pose}
            tones={WHITE}
          />
        </Mirror>
        {pose === "work" ? <Desk at={DUCK_LAPTOP} /> : null}
      </Placed>
      <Limb
        d={
          pose === "sleep"
            ? "M22 224H218"
            : "M22 223q10-8 20 0t20 0t20 0t20 0t20 0t20 0t20 0t20 0t20 0t16 0"
        }
        tones={WATER}
        width={5}
      />
    </>
  );
}

function DuckBeak({ pose }: { pose: BodyPose }) {
  if (pose === "failed")
    return <Shape d="M202 160Q218 160 220 170Q214 180 200 176Z" tones={BEAK} />;
  if (pose === "ask")
    return (
      <>
        <Shape d="M196 134Q210 136 216 148Q206 154 194 146Z" tones={BEAK} />
        <Shape d="M196 124Q212 110 221 114Q222 128 198 134Z" tones={BEAK} />
      </>
    );
  return <Shape d="M198 122Q216 120 221 130Q216 142 198 140Z" tones={BEAK} />;
}

function DuckEye({ pose }: { pose: BodyPose }) {
  if (pose === "failed") return <path d="M182 160l8 8m0-8l-8 8" {...line} strokeWidth={4} />;
  if (pose === "sleep") return <path d="M178 128q6 5 12 0" {...line} strokeWidth={4} />;
  if (pose === "done") return <path d="M178 130q6-7 12 0" {...line} strokeWidth={4} />;
  return <path d="M184 124v6" {...line} strokeWidth={8} />;
}

export function SubmarineBack({ pose }: BodyDrawingProps) {
  return (
    <Placed place={inPose(SUB_PLACE, pose)}>
      <Periscope pose={pose} />
      <Shape d="M34 184Q14 176 18 158Q34 158 42 176Z" tones={GOLD} />
      <Shape d="M34 188Q14 196 18 212Q34 212 42 194Z" tones={GOLD} />
      {pose === "failed" ? <Smoke x={42} y={154} /> : null}
      <path
        d="M68 146Q76 134 116 134Q156 134 164 146V158H68Z"
        fill={HOLE.dark}
        stroke={INK}
        strokeWidth={5}
      />
    </Placed>
  );
}

export function SubmarineFront({ pose, tones }: BodyDrawingProps) {
  return (
    <Placed place={inPose(SUB_PLACE, pose)}>
      <Wheel r={12} x={80} y={215} />
      <Wheel r={12} x={158} y={215} />
      <Shape
        d="M34 184Q38 158 78 156H160Q212 158 216 184Q212 212 160 214H78Q38 212 34 184Z"
        tones={tones}
      />
      <Shape
        d="M66 142Q116 158 166 142Q172 152 166 162Q116 176 66 162Q60 152 66 142Z"
        tones={{ ...tones, base: tones.light, dark: tones.base }}
      />
      <Light pose={pose} r={10} x={72} y={187} />
      <Light pose={pose} r={10} x={184} y={184} />
      {pose === "failed" ? <Crack d="M140 178l9 7-7 6 10 8" /> : null}
      <Mirror>
        <Arm
          ask={{ x: 190, y: 90 }}
          done={{ x: 199, y: 136 }}
          from={{ x: 178, y: 168 }}
          pose={pose}
        />
      </Mirror>
      {pose === "work" ? <Desk at={SUB_LAPTOP} shoulders={{ x: 56, y: 166 }} /> : null}
    </Placed>
  );
}

/** It goes up when the body asks, inside when it sleeps, and bends when it failed. */
function Periscope({ pose }: { pose: BodyPose }) {
  if (pose === "sleep") return null;
  if (pose === "failed")
    return (
      <>
        <Limb d="M184 162V140L202 130" tones={STEEL} width={10} />
        <Shape d="M194 114L212 122L204 144L188 136Z" tones={DARK_STEEL} />
      </>
    );
  const top = pose === "ask" ? 54 : 122;
  return (
    <>
      <Limb d={`M192 162V${top}`} tones={STEEL} width={10} />
      <Shape
        d={`M182 ${top - 10}Q182 ${top - 16} 188 ${top - 16}H206V${top + 10}H188Q182 ${top + 10} 182 ${top + 4}Z`}
        tones={DARK_STEEL}
      />
      <circle cx={208} cy={top - 3} fill="#fff2b0" r={9} stroke={INK} strokeWidth={4.5} />
    </>
  );
}
