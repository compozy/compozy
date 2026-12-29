/** Rides with legs, tracks or a wheel. */
import type { BodyDefinition, BodyPose, BodyDrawingProps } from "../contract";
import { Hand, Limb, Shape } from "../kit";
import { isDown, type Point } from "../pose";
import { DARK_STEEL, DENIM, fixed, GLOVE, INK, line, STEEL } from "../ink";
import { Arm, Crack, Desk, Light, Placed, Smoke, Wheel } from "./parts";
import { inPose, type Poses } from "./poses";
import { HOLE } from "./colors";
import {
  WALKER_LAPTOP,
  WALKER_PLACE,
  ROVER_LAPTOP,
  ROVER_PLACE,
  UNICYCLE_LAPTOP,
  UNICYCLE_PLACE,
} from "./places";

/** A steel hand with two jaws. */
function Claw({ x, y, turn = 0, size = 1 }: Point & { turn?: number; size?: number }) {
  return (
    <g transform={`translate(${x} ${y}) rotate(${turn}) scale(${size})`}>
      <Limb d="M-4 0Q-16-8-6-20" tones={STEEL} width={6} />
      <Limb d="M4 0Q16-8 6-20" tones={STEEL} width={6} />
      <Hand r={7.5} tones={DARK_STEEL} x={0} y={1} />
    </g>
  );
}
/** Hip, knee and foot of the two legs. */
const WALKER_LEGS: Poses<readonly [string, string]> = {
  wait: ["M92 178L68 194L82 212", "M148 178L172 194L158 212"],
  work: ["M92 178L68 194L82 212", "M148 178L172 194L158 212"],
  sleep: ["M88 196L54 196L74 214", "M152 196L186 196L166 214"],
  failed: ["M92 182L62 188L70 212", "M150 200L182 206L188 218"],
};

export function WalkerBack({ pose }: BodyDrawingProps) {
  const [left, right] = inPose(WALKER_LEGS, pose);
  return (
    <>
      <Limb d={left} tones={STEEL} width={10} />
      <Limb d={right} tones={STEEL} width={10} />
      <Shape d="M54 225Q54 209 80 209Q104 209 104 225Z" tones={DARK_STEEL} />
      {pose === "failed" ? null : (
        <Shape d="M136 225Q136 209 160 209Q186 209 186 225Z" tones={DARK_STEEL} />
      )}
      <Placed place={inPose(WALKER_PLACE, pose)}>
        <path
          d="M62 140Q70 126 120 126Q170 126 178 140V150H62Z"
          fill={HOLE.dark}
          stroke={INK}
          strokeWidth={5}
        />
        {pose === "failed" ? <Smoke x={58} y={140} /> : null}
      </Placed>
    </>
  );
}

export function WalkerFront({ pose, tones }: BodyDrawingProps) {
  return (
    <Placed place={inPose(WALKER_PLACE, pose)}>
      {pose === "work" ? null : <WalkerArm pose={pose} side={-1} />}
      {pose === "work" || pose === "done" ? null : <WalkerArm pose={pose} side={1} />}
      <Arm
        done={{ x: 196, y: 134 }}
        from={{ x: 172, y: 160 }}
        hand={STEEL}
        pose={pose}
        tones={STEEL}
      />
      <Shape d="M60 136Q120 154 180 136L171 174Q169 186 155 186H85Q71 186 69 174Z" tones={tones}>
        <path
          d="M72 190L88 172H104L88 190ZM104 190L120 172H136L120 190ZM136 190L152 172H168L152 190Z"
          fill={INK}
          opacity={0.75}
        />
      </Shape>
      <Light pose={pose} x={83} y={159} />
      <Light pose={pose} x={157} y={159} />
      {pose === "failed" ? <Crack d="M100 154l8 6-6 5 9 7" /> : null}
      {pose === "work" ? (
        <Desk at={WALKER_LAPTOP} hand={STEEL} shoulders={{ x: 56, y: 156 }} />
      ) : null}
    </Placed>
  );
}

function WalkerArm({ pose, side }: { pose: BodyPose; side: 1 | -1 }) {
  const mirror = side < 0 ? "translate(240 0) scale(-1 1)" : undefined;
  if (pose === "ask" && side > 0)
    return (
      <>
        <Limb d="M174 156Q208 150 202 102" tones={STEEL} width={11} />
        <Claw size={1.45} turn={-4} x={202} y={94} />
      </>
    );
  const hang = pose === "sleep";
  return (
    <g transform={mirror}>
      <Limb
        d={hang ? "M174 160Q200 160 198 180" : "M174 156Q202 158 200 180"}
        tones={STEEL}
        width={10}
      />
      <Claw turn={180} x={hang ? 198 : 200} y={hang ? 178 : 184} />
    </g>
  );
}

export function RoverBack({ pose }: BodyDrawingProps) {
  return (
    <>
      <Placed place={inPose(ROVER_PLACE, pose)}>
        <Limb d="M58 168V136" tones={DARK_STEEL} width={12} />
        {pose === "failed" ? <Smoke x={56} y={126} /> : null}
        <path
          d="M68 142Q76 128 120 128Q164 128 172 142V152H68Z"
          fill={HOLE.dark}
          stroke={INK}
          strokeWidth={5}
        />
      </Placed>
    </>
  );
}

export function RoverFront({ pose, tones }: BodyDrawingProps) {
  return (
    <>
      <Placed place={inPose(ROVER_PLACE, pose)}>
        <Shape
          d="M66 138Q120 156 174 138L180 158Q196 162 196 186H46Q44 162 60 158Z"
          tones={tones}
        />
        <Light pose={pose} r={8} x={180} y={174} />
        <Arm
          ask={{ x: 195, y: 92 }}
          done={{ x: 199, y: 140 }}
          from={{ x: 158, y: 162 }}
          pose={pose}
        />
        {pose === "failed" ? <Crack d="M84 156l8 6-7 6 10 7" /> : null}
      </Placed>
      <Tracks broken={pose === "failed"} />
      {pose === "work" ? <Desk at={ROVER_LAPTOP} shoulders={{ x: 54, y: 156 }} /> : null}
    </>
  );
}

const TRACK = "M52 184H188Q210 184 210 205Q210 226 188 226H52Q30 226 30 205Q30 184 52 184Z";

function Tracks({ broken }: { broken: boolean }) {
  const track = broken
    ? "M52 184H172L166 196L180 200L170 212L178 226H52Q30 226 30 205Q30 184 52 184Z"
    : TRACK;
  return (
    <>
      <Shape d={track} tones={DARK_STEEL} />
      <path
        d="M66 185v5M92 185v5M118 185v5M144 185v5M66 220v5M92 220v5M118 220v5M144 220v5"
        {...line}
        strokeWidth={4}
      />
      {(broken ? [54, 90, 126] : [54, 98, 142, 186]).map(x => (
        <Wheel hub={DARK_STEEL.light} key={x} r={11.5} x={x} y={205} />
      ))}
      {broken ? (
        <>
          <Limb d="M178 222Q196 214 214 222" tones={DARK_STEEL} width={7} />
          <Wheel hub={DARK_STEEL.light} r={11.5} x={204} y={202} />
        </>
      ) : null}
    </>
  );
}
const STRIPE = fixed("#fff3df");
const SHOE = fixed("#8a5a3c");

export function UnicycleBack({ pose, tones }: BodyDrawingProps) {
  return (
    <>
      {isDown(pose) ? (
        <LooseWheel pose={pose} tones={tones} />
      ) : (
        <Placed place={inPose(UNICYCLE_PLACE, pose)}>
          <BigWheel tones={tones} />
        </Placed>
      )}
      <Placed place={inPose(UNICYCLE_PLACE, pose)}>
        <BalanceArms pose={pose} tones={tones} />
        <Shape d="M98 130H142Q148 150 146 168H94Q92 150 98 130Z" tones={tones} />
        <path d="M95 162H145" stroke={STRIPE.base} strokeWidth={5} />
      </Placed>
    </>
  );
}

export function UnicycleFront({ pose, tones }: BodyDrawingProps) {
  return (
    <Placed place={inPose(UNICYCLE_PLACE, pose)}>
      <Shape
        d="M94 126Q120 140 146 126Q152 132 148 138Q120 150 92 138Q88 132 94 126Z"
        tones={STRIPE}
      />
      <Legs pose={pose} />
      <Arm
        ask={{ x: 195, y: 74 }}
        done={{ x: 192, y: 128 }}
        from={{ x: 142, y: 150 }}
        pose={pose}
        tones={tones}
      />
      {pose === "work" ? (
        <Desk at={UNICYCLE_LAPTOP} shoulders={{ x: 26, y: 148 }} tones={tones} />
      ) : null}
      {pose === "failed" ? (
        <>
          <Hand x={72} y={100} />
          <Hand x={168} y={100} />
        </>
      ) : null}
    </Placed>
  );
}

type Colors = Parameters<BodyDefinition["Back"]>[0]["tones"];

function BigWheel({ tones }: { tones: Colors }) {
  return (
    <>
      <circle cx={120} cy={193} fill={DARK_STEEL.base} r={32} stroke={INK} strokeWidth={5} />
      <circle cx={120} cy={193} fill={tones.light} r={21} stroke={INK} strokeWidth={4} />
      <path d="M120 173V213M103 183L137 203M137 183L103 203" {...line} strokeWidth={3} />
      <Limb d="M120 166V193" tones={STEEL} width={8} />
    </>
  );
}

function LooseWheel({ pose, tones }: { pose: BodyPose; tones: Colors }) {
  if (pose === "sleep")
    return (
      <g transform="translate(60 0)">
        <BigWheel tones={tones} />
      </g>
    );
  return (
    <g transform="translate(20 58) rotate(24 180 176) scale(.92 .8)">
      <Shape
        d="M150 150Q182 140 200 166L190 182L204 196Q184 220 156 208Q132 180 150 150Z"
        tones={DARK_STEEL}
      />
      <Shape
        d="M158 162Q178 156 188 172L180 184L186 194Q174 206 162 198Q148 180 158 162Z"
        tones={tones}
      />
      <path d="M160 170L182 194M178 166L162 194" {...line} strokeWidth={3} />
    </g>
  );
}

function BalanceArms({ pose, tones }: { pose: BodyPose; tones: Colors }) {
  if (pose === "work") return null;
  if (pose === "sleep")
    return (
      <>
        <Limb d="M100 144Q82 156 92 172" tones={tones} width={11} />
        <Limb d="M140 144Q158 156 148 172" tones={tones} width={11} />
      </>
    );
  if (pose === "failed")
    return (
      <>
        <Limb d="M98 146Q66 146 70 108" tones={tones} width={11} />
        <Limb d="M142 146Q174 146 170 108" tones={tones} width={11} />
      </>
    );
  return (
    <>
      <Limb d="M100 144Q70 156 44 146" tones={tones} width={11} />
      <Hand x={40} y={144} tones={GLOVE} />
      {pose === "wait" ? (
        <>
          <Limb d="M140 144Q170 156 196 146" tones={tones} width={11} />
          <Hand x={200} y={144} tones={GLOVE} />
        </>
      ) : null}
    </>
  );
}

function Legs({ pose }: { pose: BodyPose }) {
  if (isDown(pose))
    return (
      <>
        <Limb d="M106 170Q86 176 78 178" tones={DENIM} width={13} />
        <Limb d="M134 170Q154 176 162 178" tones={DENIM} width={13} />
        <Shape d="M62 176a11 11 0 1 1 22 0a11 11 0 1 1-22 0z" tones={SHOE} />
        <Shape d="M156 176a11 11 0 1 1 22 0a11 11 0 1 1-22 0z" tones={SHOE} />
      </>
    );
  return (
    <>
      <Limb d="M104 166Q74 176 90 194" tones={DENIM} width={12} />
      <Limb d="M136 166Q166 170 150 184" tones={DENIM} width={12} />
      <Shape d="M76 206q0-12 14-12q12 0 12 12z" tones={SHOE} />
      <Shape d="M138 196q0-12 12-12q14 0 14 12z" tones={SHOE} />
    </>
  );
}
