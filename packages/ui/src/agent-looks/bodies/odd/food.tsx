/** Things from the kitchen: a cup and an ice cream. */
import type { BodyPose, BodyDrawingProps } from "../contract";
import { Limb, Shape } from "../kit";
import { isDown } from "../pose";
import { fixed, inside, INK, line, STEEL, thin, WHITE, WOOD } from "../ink";
import { Arm, Crack, Desk, Placed } from "../rides/parts";
import { inPose } from "../rides/poses";
import { RED } from "../rides/colors";
import { CUP_LAPTOP, CUP_PLACE, CONE_LAPTOP, CONE_PLACE } from "./places";

const TEA = fixed("#b06f3a");

export function TeacupBack({ pose, tones }: BodyDrawingProps) {
  return (
    <>
      {pose === "failed" ? (
        <Shape
          d="M20 216Q30 204 60 208Q110 200 150 212Q176 220 150 228H40Q14 228 20 216Z"
          tones={TEA}
        />
      ) : (
        <Shape d="M34 212H194Q188 228 150 228H78Q40 228 34 212Z" tones={WHITE} />
      )}
      <Placed place={inPose(CUP_PLACE, pose)}>
        {pose === "failed" ? (
          <Limb d="M174 162L190 160M168 196L180 194" tones={tones} width={10} />
        ) : (
          <Limb d="M172 164Q208 156 206 180Q202 202 164 198" tones={tones} width={10} />
        )}
        <path
          d="M50 154Q56 138 114 138Q172 138 178 154Q170 174 114 174Q58 174 50 154Z"
          fill={TEA.dark}
          stroke={INK}
          strokeWidth={5}
        />
      </Placed>
      {pose === "failed" ? (
        <Limb d="M192 204Q216 194 216 210Q214 222 194 222" tones={tones} width={9} />
      ) : null}
      {isDown(pose) ? null : <Steam pose={pose} />}
    </>
  );
}

export function TeacupFront({ pose, tones }: BodyDrawingProps) {
  return (
    <Placed place={inPose(CUP_PLACE, pose)}>
      <Shape d="M48 152Q114 174 180 152Q178 204 142 216H86Q50 204 48 152Z" tones={tones}>
        <path d="M44 160Q114 182 184 160" fill="none" stroke={tones.light} strokeWidth={12} />
        <path d="M44 168Q114 190 184 168" {...thin} />
      </Shape>
      {pose === "sleep" ? (
        <>
          <path d="M72 162Q70 178 72 186" {...line} strokeWidth={4} />
          <Shape d="M62 186H82V206L72 212L62 206Z" tones={RED} />
        </>
      ) : null}
      {pose === "failed" ? <Crack d="M142 168l-10 8 9 8-11 7 6 8" /> : null}
      {pose === "ask" ? <Spoon /> : null}
      <Arm done={{ x: 200, y: 134 }} from={{ x: 162, y: 164 }} pose={pose} tones={WHITE} />
      {pose === "work" ? <Desk at={CUP_LAPTOP} /> : null}
    </Placed>
  );
}

/** The cup knocks with its spoon, high beside the head. */
function Spoon() {
  return (
    <>
      <Limb d="M160 164L190 132" tones={WHITE} width={11} />
      <Limb d="M194 144L202 84" tones={STEEL} width={7} />
      <Shape d="M190 66Q190 40 206 42Q222 44 218 70Q214 88 203 88Q190 86 190 66Z" tones={STEEL} />
      <circle cx={196} cy={124} fill="#fff3df" r={11} stroke={INK} strokeWidth={5} />
    </>
  );
}

function Steam({ pose }: { pose: BodyPose }) {
  const right = pose === "wait" || pose === "work";
  return (
    <>
      <Limb d="M36 138q-9-9 0-18t0-18" tones={WHITE} width={5} />
      {right ? <Limb d="M194 138q9-9 0-18t0-18" tones={WHITE} width={5} /> : null}
    </>
  );
}

export function ConeBack({ pose, tones }: BodyDrawingProps) {
  return (
    <>
      {pose === "failed" ? (
        <Shape
          d="M44 218Q56 206 84 212Q120 204 160 212Q196 208 200 220Q196 229 160 228H64Q42 228 44 218Z"
          tones={tones}
        />
      ) : null}
      {isDown(pose) ? null : (
        <>
          <Limb d="M100 200L90 214" tones={WHITE} width={9} />
          <Limb d="M140 200L150 214" tones={WHITE} width={9} />
          <Shape d="M68 226q-1-15 13-15q14 0 14 15z" tones={RED} />
          <Shape d="M172 226q1-15-13-15q-14 0-14 15z" tones={RED} />
        </>
      )}
      <Placed place={inPose(CONE_PLACE, pose)}>
        <Shape
          d="M60 146Q68 124 120 124Q172 124 180 146Q170 160 120 160Q70 160 60 146Z"
          tones={inside(tones)}
        />
      </Placed>
    </>
  );
}

export function ConeFront({ pose, tones }: BodyDrawingProps) {
  return (
    <>
      <Placed place={inPose(CONE_PLACE, pose)}>
        <Shape
          d={
            pose === "failed"
              ? "M70 160H170L138 204L128 196L122 208L112 198Z"
              : "M66 154H174L128 216Q120 224 112 216Z"
          }
          tones={WOOD}
        >
          <path
            d="M78 150L136 220M106 150L152 206M134 150L166 190M162 150L104 220M134 150L88 206M106 150L74 190"
            stroke={WOOD.dark}
            strokeWidth={3.5}
          />
        </Shape>
        <Shape
          d={
            pose === "failed"
              ? "M58 146Q120 160 182 146Q190 160 182 170Q182 200 172 200Q163 200 164 178Q154 184 144 178Q142 192 132 190Q124 188 124 178Q112 186 102 178Q98 212 87 210Q77 206 80 180Q60 180 57 164Q54 154 58 146Z"
              : "M56 142Q120 156 184 142Q193 154 184 165Q172 174 162 166Q152 178 140 169Q131 181 120 179Q109 178 104 168Q92 178 80 167Q64 174 55 162Q49 152 56 142Z"
          }
          tones={tones}
        />
        <Arm
          ask={{ x: 195, y: 88 }}
          done={{ x: 200, y: 140 }}
          from={{ x: 168, y: 170 }}
          pose={pose}
          tones={WHITE}
        />
        {pose === "work" ? (
          <Desk at={CONE_LAPTOP} shoulders={{ x: 48, y: 174 }} tones={WHITE} />
        ) : null}
      </Placed>
      {pose === "sleep" ? (
        <>
          <Limb d="M106 212L88 216" tones={WHITE} width={9} />
          <Limb d="M134 212L152 216" tones={WHITE} width={9} />
          <Shape d="M66 215q0-13 12-13t12 13t-12 12t-12-12z" tones={RED} />
          <Shape d="M150 215q0-13 12-13t12 13t-12 12t-12-12z" tones={RED} />
        </>
      ) : null}
    </>
  );
}
