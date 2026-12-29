/** Rides that fly. */
import type { BodyPose, BodyDrawingProps } from "../contract";
import { Limb, Shape } from "../kit";
import { isDown } from "../pose";
import { DARK_STEEL, fixed, GOLD, INK, STEEL, WHITE } from "../ink";
import { Arm, Crack, Desk, Placed, Smoke } from "./parts";
import { inPose } from "./poses";
import { GLASS_OFF, HOLE } from "./colors";
import { SAUCER_LAPTOP, SAUCER_PLACE, ROCKET_LAPTOP, ROCKET_PLACE } from "./places";

const FLAME = fixed("#f58a3c");
const RIM = [
  { x: 54, y: 169 },
  { x: 82, y: 177 },
  { x: 158, y: 177 },
  { x: 186, y: 169 },
];

export function SaucerBack({ pose, tones }: BodyDrawingProps) {
  return (
    <>
      {isDown(pose) ? null : <path d="M94 188L70 227H170L146 188Z" fill="#ffe27a" opacity={0.8} />}
      <Placed place={inPose(SAUCER_PLACE, pose)}>
        {pose === "sleep" ? (
          <>
            <Limb d="M84 190L70 212" tones={STEEL} width={8} />
            <Limb d="M156 190L170 212" tones={STEEL} width={8} />
          </>
        ) : null}
        <Shape d="M78 184H162Q156 204 120 204Q84 204 78 184Z" tones={DARK_STEEL} />
        <Shape
          d="M34 168Q36 148 120 144Q204 148 206 168Q204 188 120 193Q36 188 34 168Z"
          tones={tones}
        />
        <path
          d="M66 150Q72 134 120 134Q168 134 174 150Q168 164 120 166Q72 164 66 150Z"
          fill={HOLE.dark}
          stroke={INK}
          strokeWidth={5}
        />
        {pose === "failed" ? <Smoke x={42} y={148} /> : null}
      </Placed>
    </>
  );
}

export function SaucerFront({ pose, tones }: BodyDrawingProps) {
  return (
    <Placed place={inPose(SAUCER_PLACE, pose)}>
      <Shape
        d="M64 146Q74 158 120 160Q166 158 176 146Q184 166 120 170Q56 166 64 146Z"
        tones={{ ...tones, base: tones.light, dark: tones.base }}
      />
      {RIM.map(({ x, y }, index) => (
        <circle
          cx={x}
          cy={y}
          fill={isDown(pose) ? GLASS_OFF : GOLD.base}
          key={x}
          r={pose === "failed" && index === 2 ? 0 : 6}
          stroke={INK}
          strokeWidth={3.5}
        />
      ))}
      {pose === "failed" ? <Crack d="M146 170l8 6-5 6 9 6" /> : null}
      <Arm
        ask={{ x: 195, y: 98 }}
        done={{ x: 198, y: 140 }}
        from={{ x: 164, y: 162 }}
        pose={pose}
      />
      {pose === "work" ? <Desk at={SAUCER_LAPTOP} shoulders={{ x: 54, y: 164 }} /> : null}
    </Placed>
  );
}

function Flame({ pose }: { pose: BodyPose }) {
  if (isDown(pose)) return null;
  const tip = pose === "done" ? 246 : 238;
  return (
    <>
      <Shape
        d={`M98 206Q92 222 104 ${tip - 8}Q108 ${tip - 14} 112 ${tip - 12}Q116 ${tip} 120 ${tip}Q124 ${tip} 128 ${tip - 12}Q132 ${tip - 14} 136 ${tip - 8}Q148 222 142 206Z`}
        tones={FLAME}
      />
      <path d={`M110 208Q108 220 120 ${tip - 10}Q132 220 130 208Z`} fill="#ffe27a" />
    </>
  );
}

export function RocketBack({ pose, tones }: BodyDrawingProps) {
  return (
    <Placed place={inPose(ROCKET_PLACE, pose)}>
      <Flame pose={pose} />
      <Shape d="M100 196H140L146 212H94Z" tones={DARK_STEEL} />
      <Shape d="M86 162Q50 176 48 216Q66 204 92 206Z" tones={tones} />
      {pose === "failed" ? (
        <Shape d="M154 176L176 186L170 200L190 212L150 206Z" tones={tones} />
      ) : (
        <Shape d="M154 162Q190 176 192 216Q174 204 148 206Z" tones={tones} />
      )}
      <path
        d="M80 148Q84 136 120 136Q156 136 160 148Q156 160 120 162Q84 160 80 148Z"
        fill={HOLE.dark}
        stroke={INK}
        strokeWidth={5}
      />
      {pose === "failed" ? <Smoke x={58} y={154} /> : null}
    </Placed>
  );
}

export function RocketFront({ pose, tones }: BodyDrawingProps) {
  return (
    <Placed place={inPose(ROCKET_PLACE, pose)}>
      <Shape d="M82 152Q120 164 158 152Q164 180 148 206H92Q76 180 82 152Z" tones={WHITE} />
      <Shape
        d="M76 144Q80 154 120 156Q160 154 164 144Q168 152 163 162Q150 170 120 170Q90 170 77 162Q72 152 76 144Z"
        tones={tones}
      />
      <Shape d="M88 198Q120 206 152 198L148 209H92Z" tones={tones} />
      <Arm
        ask={{ x: 195, y: 98 }}
        done={{ x: 192, y: 146 }}
        from={{ x: 156, y: 176 }}
        pose={pose}
      />
      {pose === "failed" ? <Crack d="M98 174l8 6-6 6 10 7" /> : null}
      {pose === "work" ? <Desk at={ROCKET_LAPTOP} shoulders={{ x: 40, y: 172 }} /> : null}
    </Placed>
  );
}
