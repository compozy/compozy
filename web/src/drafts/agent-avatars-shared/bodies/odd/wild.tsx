/** Things that move on their own: a snail, a ghost, a cloud and a crab. */
import type { BodyDefinition, BodyPose, BodyDrawingProps } from "../contract";
import { Limb, Shape } from "../kit";
import { isDown, type Point } from "../pose";
import { fixed, GOLD, inside, INK, line, STEEL, thin } from "../ink";
import { Arm, Crack, Desk, Placed, Plaster } from "../rides/parts";
import { inPose, type Poses } from "../rides/poses";
import { RED, WATER } from "../rides/colors";
import {
  SNAIL_LAPTOP,
  GHOST_LAPTOP,
  GHOST_PLACE,
  CLOUD_LAPTOP,
  CLOUD_PLACE,
  CRAB_LAPTOP,
  CRAB_PLACE,
} from "./places";

type Tones = Parameters<BodyDefinition["Back"]>[0]["tones"];
const SKIN = fixed("#f0c987");

export function SnailBack({ pose, tones }: BodyDrawingProps) {
  return (
    <>
      {pose === "ask" ? <SnailFlag /> : null}
      <Arm done={{ x: 200, y: 84 }} from={{ x: 170, y: 124 }} pose={pose} tones={SKIN} width={13} />
      <SnailShell pose={pose} tones={tones} />
      <path
        d={
          isDown(pose)
            ? "M36 184Q44 170 84 170Q126 170 132 184Z"
            : "M40 162Q46 148 84 148Q122 148 128 162Q120 176 84 176Q48 176 40 162Z"
        }
        fill={SKIN.dark}
        stroke={INK}
        strokeWidth={5}
      />
    </>
  );
}

export function SnailFront({ pose }: BodyDrawingProps) {
  return (
    <>
      <Shape
        d={
          isDown(pose)
            ? "M34 182Q84 200 134 182Q138 202 158 206Q196 206 214 218Q218 226 208 226H42Q26 226 26 210Q26 194 34 182Z"
            : "M38 160Q84 178 130 160Q126 192 154 204Q194 206 216 218Q220 226 210 226H54Q38 226 38 208Q46 184 38 160Z"
        }
        tones={SKIN}
      />
      {pose === "work" ? <Desk at={SNAIL_LAPTOP} hand={SKIN} /> : null}
    </>
  );
}

function SnailShell({ pose, tones }: { pose: BodyPose; tones: Tones }) {
  const failed = pose === "failed";
  return (
    <g transform={failed ? "translate(-6 5) rotate(22 170 160)" : undefined}>
      <Shape
        d="M122 158Q122 108 170 108Q218 110 217 162Q214 212 166 212Q122 210 122 158Z"
        tones={tones}
      />
      <path
        d="M172 162q-4-10 6-12q16 0 14 18q-4 20-26 18q-24-4-22-30q4-26 32-26"
        {...line}
        strokeWidth={5.5}
      />
      {failed ? (
        <>
          <Crack d="M176 110l-8 12 10 6-9 10" />
          <Plaster turn={8} x={198} y={136} />
        </>
      ) : null}
    </g>
  );
}

function SnailFlag() {
  return (
    <>
      <Limb d="M176 118V46" tones={STEEL} width={6} />
      <Shape d="M178 44Q198 36 222 48L210 62L222 78Q198 70 178 78Z" tones={RED} />
    </>
  );
}
const GHOST_HEM: Poses<string> = {
  wait: "Q164 150 170 176Q178 200 208 192Q200 218 170 214Q156 212 148 202Q136 218 121 204Q106 220 94 203Q82 214 68 200Q74 168 86 138Z",
  // A sheet on the floor.
  sleep:
    "Q168 152 176 178Q204 186 212 206Q204 212 184 208Q168 214 150 208Q132 214 114 208Q92 214 74 208Q50 214 28 206Q38 184 64 178Q72 152 86 138Z",
  failed:
    "Q164 150 170 176L186 200L166 194L160 214L146 198L134 216L120 200L104 214L94 198L76 212L68 192L52 200Q72 168 86 138Z",
};

export function GhostBack({ pose, tones }: BodyDrawingProps) {
  return (
    <Placed place={inPose(GHOST_PLACE, pose)}>
      <Shape d={`M86 138Q120 124 154 138${inPose(GHOST_HEM, pose)}`} tones={tones} />
      {pose === "work" || pose === "sleep" ? null : (
        <GhostSleeve pose={pose} side={-1} tones={tones} />
      )}
      {pose === "wait" || pose === "failed" ? (
        <GhostSleeve pose={pose} side={1} tones={tones} />
      ) : null}
    </Placed>
  );
}

export function GhostFront({ pose, tones }: BodyDrawingProps) {
  return (
    <Placed place={inPose(GHOST_PLACE, pose)}>
      <Shape
        d="M80 138Q120 154 160 138Q168 148 160 156Q152 164 142 158Q132 168 120 162Q108 168 98 158Q88 164 80 156Q72 148 80 138Z"
        tones={tones}
      />
      <Arm
        ask={{ x: 195, y: 92 }}
        done={{ x: 200, y: 142 }}
        from={{ x: 156, y: 166 }}
        hand={tones}
        pose={pose}
        tones={tones}
        width={17}
      />
      {pose === "failed" ? (
        <path d="M96 172q8-8 14 0q-2 10-10 9t-4-9zM140 188q6-6 11 1q-3 8-9 6t-2-7z" fill={INK} />
      ) : null}
      {pose === "work" ? (
        <Desk at={GHOST_LAPTOP} hand={tones} shoulders={{ x: 40, y: 164 }} tones={tones} />
      ) : null}
    </Placed>
  );
}

function GhostSleeve({ pose, side, tones }: { pose: BodyPose; side: 1 | -1; tones: Tones }) {
  const d =
    pose === "failed"
      ? "M150 154Q172 158 180 190Q166 200 156 188Q146 176 144 166Z"
      : "M150 154Q180 156 188 176Q172 192 156 182Q146 176 144 166Z";
  return (
    <g transform={side < 0 ? "matrix(-1 0 0 1 240 0)" : undefined}>
      <Shape d={d} tones={tones} />
    </g>
  );
}
const STORM = fixed("#7c8296");
const BOWS = ["#ea5a55", "#f2bd4b", "#63b56a", "#6f7fe0"] as const;

export function CloudBack({ pose, tones }: BodyDrawingProps) {
  return (
    <>
      <Weather pose={pose} />
      <Placed place={inPose(CLOUD_PLACE, pose)}>
        {pose === "done" ? <Rainbow /> : null}
        <Shape
          d="M44 170Q46 138 82 144Q96 124 122 130Q152 122 164 144Q196 140 198 170Z"
          tones={inside(pose === "failed" ? STORM : tones)}
        />
      </Placed>
    </>
  );
}

export function CloudFront({ pose, tones }: BodyDrawingProps) {
  const own = pose === "failed" ? STORM : tones;
  return (
    <Placed place={inPose(CLOUD_PLACE, pose)}>
      <Arm
        ask={{ x: 195, y: 90 }}
        from={{ x: 178, y: 170 }}
        hand={own}
        pose={pose}
        tones={own}
        width={17}
      />
      <Shape
        d="M56 204Q22 212 18 184Q16 164 36 160Q40 142 60 146Q78 148 82 162Q100 172 120 165Q140 172 158 162Q162 148 180 146Q200 142 204 160Q224 164 222 184Q218 212 184 204Q172 218 154 208Q138 220 120 210Q102 220 86 208Q68 218 56 204Z"
        tones={own}
      />
      {pose === "work" ? <Desk at={CLOUD_LAPTOP} hand={own} /> : null}
    </Placed>
  );
}

/** The arc is behind the cloud, at the height of its shoulders. */
function Rainbow() {
  return (
    <>
      <path
        d="M150 186V166A27 32 0 0 1 204 166V186"
        {...line}
        strokeWidth={40}
        strokeLinecap="butt"
      />
      {BOWS.map((color, index) => {
        const r = 40 - index * 8;
        return (
          <path
            d={`M${177 - r} 186V166A${r} ${r + 5} 0 0 1 ${177 + r} 166V186`}
            fill="none"
            key={color}
            stroke={color}
            strokeWidth={8.5}
          />
        );
      })}
    </>
  );
}

function Weather({ pose }: { pose: BodyPose }) {
  if (pose === "failed")
    return (
      <>
        <Drops
          at={[
            { x: 60, y: 212 },
            { x: 186, y: 212 },
            { x: 160, y: 218 },
          ]}
        />
        <Shape d="M110 186H142L130 204H146L106 234L114 212H98Z" tones={GOLD} />
      </>
    );
  if (pose === "wait" || pose === "work")
    return (
      <Drops
        at={[
          { x: 66, y: 212 },
          { x: 118, y: 218 },
          { x: 170, y: 211 },
        ]}
      />
    );
  return null;
}

function Drops({ at }: { at: readonly Point[] }) {
  return at.map(({ x, y }) => (
    <path
      d={`M${x + 3} ${y - 12}Q${x + 13} ${y + 5} ${x + 1} ${y + 10}Q${x - 13} ${y + 7} ${x + 3} ${y - 12}Z`}
      fill={WATER.base}
      key={x}
      stroke={INK}
      strokeLinejoin="round"
      strokeWidth={4}
    />
  ));
}
const LEGS = ["M62 188Q40 186 30 210", "M72 200Q52 202 44 224", "M86 206Q74 212 70 228"] as const;
const FLAT_LEGS = [
  "M60 186Q38 184 32 200",
  "M70 198Q46 200 34 212",
  "M86 204Q66 210 58 214",
] as const;

export function CrabBack({ pose, tones }: BodyDrawingProps) {
  return (
    <Placed place={inPose(CRAB_PLACE, pose)}>
      {[1, -1].map(side => (
        <g key={side} transform={side < 0 ? "matrix(-1 0 0 1 240 0)" : undefined}>
          {(isDown(pose) ? FLAT_LEGS : LEGS).map(d => (
            <Limb d={d} key={d} tones={tones} width={8} />
          ))}
        </g>
      ))}
      <path
        d="M52 164Q62 142 120 142Q178 142 188 164Q178 182 120 182Q62 182 52 164Z"
        fill={tones.dark}
        stroke={INK}
        strokeWidth={5}
      />
    </Placed>
  );
}

export function CrabFront({ pose, tones }: BodyDrawingProps) {
  return (
    <Placed place={inPose(CRAB_PLACE, pose)}>
      <Shape
        d="M46 162Q120 186 194 162Q204 186 184 202Q160 216 120 216Q80 216 56 202Q36 186 46 162Z"
        tones={tones}
      >
        <path d="M62 184q6 6 12 2M166 186q8 4 14-2" {...thin} />
        <circle cx={84} cy={197} fill={tones.light} r={5} />
        <circle cx={156} cy={197} fill={tones.light} r={5} />
      </Shape>
      {pose === "failed" ? <Crack d="M92 176l9 7-7 7 11 8" /> : null}
      {pose === "work" ? <Desk at={CRAB_LAPTOP} hand={tones} /> : null}
      <CrabClaw pose={pose} side={-1} tones={tones} />
      <CrabClaw pose={pose} side={1} tones={tones} />
    </Placed>
  );
}

interface ClawPlace extends Point {
  turn: number;
  size: number;
}

const CLAW_REST: ClawPlace = { x: 197, y: 142, turn: 12, size: 0.9 };
const CLAW_UP: ClawPlace = { x: 196, y: 112, turn: 6, size: 1 };
const CLAWS: Readonly<Record<BodyPose, { left: ClawPlace; right: ClawPlace } | null>> = {
  wait: { left: CLAW_REST, right: CLAW_REST },
  work: null,
  ask: { left: CLAW_REST, right: { x: 198, y: 82, turn: 4, size: 1.3 } },
  done: { left: CLAW_UP, right: CLAW_UP },
  sleep: {
    left: { x: 164, y: 196, turn: -70, size: 0.85 },
    right: { x: 164, y: 196, turn: -70, size: 0.85 },
  },
  failed: {
    left: { x: 192, y: 200, turn: 118, size: 0.85 },
    right: { x: 192, y: 188, turn: 118, size: 0.85 },
  },
};

function CrabClaw({ pose, side, tones }: { pose: BodyPose; side: 1 | -1; tones: Tones }) {
  const claw = CLAWS[pose]?.[side < 0 ? "left" : "right"];
  if (!claw) return null;
  return (
    <g transform={side < 0 ? "matrix(-1 0 0 1 240 0)" : undefined}>
      {pose === "sleep" ? null : (
        <Limb d={`M178 176Q204 178 ${claw.x} ${claw.y + 6}`} tones={tones} width={9} />
      )}
      <g transform={`translate(${claw.x} ${claw.y}) rotate(${claw.turn}) scale(${claw.size})`}>
        <Shape
          d="M0 14Q-20 12-22-8Q-22-26-8-34Q-8-20-1-12Q8-20 10-32Q24-22 21-4Q18 12 0 14Z"
          tones={tones}
        />
      </g>
    </g>
  );
}
