/** Things from the house: a box, a pot and a toy. */
import type { BodyDefinition, BodyPose, BodyDrawingProps } from "../contract";
import { Limb, OpenHand, Shape, ThumbUp } from "../kit";
import { isDown, type Point } from "../pose";
import { fixed, GOLD, inside, INK, LEAF, STEEL, thin, WHITE } from "../ink";
import { Arm, Crack, Desk, Placed } from "../rides/parts";
import { inPose } from "../rides/poses";
import { RED } from "../rides/colors";
import {
  BOX_LAPTOP,
  BOX_PLACE,
  POT_LAPTOP,
  POT_PLACE,
  SPRING_CHIN,
  SPRING_LAPTOP,
  SPRING_PLACE,
} from "./places";

const LEG = fixed("#5d6d92");
const SOIL = fixed("#7a5138");
const DRY = fixed("#b08a4e");
const PETAL = fixed("#f28fb8");

export function BoxBack({ pose, tones }: BodyDrawingProps) {
  return (
    <>
      {isDown(pose) ? null : (
        <>
          <Limb d="M102 196V214" tones={LEG} width={12} />
          <Limb d="M138 196V214" tones={LEG} width={12} />
          <Shape d="M84 226q-1-16 15-16q14 0 14 16z" tones={WHITE} />
          <Shape d="M156 226q1-16-15-16q-14 0-14 16z" tones={WHITE} />
        </>
      )}
      <Placed place={inPose(BOX_PLACE, pose)}>
        <path
          d="M64 148L80 130H160L176 148Z"
          fill={tones.dark}
          stroke={INK}
          strokeLinejoin="round"
          strokeWidth={5}
        />
      </Placed>
    </>
  );
}

export function BoxFront({ pose, tones }: BodyDrawingProps) {
  return (
    <Placed place={inPose(BOX_PLACE, pose)}>
      <Shape
        d={
          pose === "failed"
            ? "M64 146H176V176L162 182L170 192L156 198L160 210H70Q64 210 64 206Z"
            : "M64 146H176V205Q176 210 171 210H69Q64 210 64 205Z"
        }
        tones={tones}
      >
        <path d="M108 140H132V160L126 156L120 161L114 156L108 160Z" fill="#f6e3b8" />
        <path d="M108 146V160L114 156L120 161L126 156L132 160V146" {...thin} strokeWidth={3} />
      </Shape>
      <BoxFlaps pose={pose} tones={tones} />
      <path d="M78 200V184M72 190L78 183L84 190M94 200V184M88 190L94 183L100 190" {...thin} />
      {pose === "failed" ? (
        <Shape d="M166 212L178 196L196 204L186 218Z" tones={tones} />
      ) : (
        <path d="M144 186H162L160 194Q153 200 146 194ZM153 198V203M147 203H159" {...thin} />
      )}
      <Arm
        ask={{ x: 195, y: 92 }}
        done={{ x: 202, y: 146 }}
        from={{ x: 170, y: 172 }}
        pose={pose}
        tones={WHITE}
      />
      {pose === "work" ? (
        <Desk at={BOX_LAPTOP} shoulders={{ x: 54, y: 172 }} tones={WHITE} />
      ) : null}
    </Placed>
  );
}

type Tones = Parameters<BodyDefinition["Back"]>[0]["tones"];

function BoxFlaps({ pose, tones }: { pose: BodyPose; tones: Tones }) {
  const flap = { ...tones, base: tones.light, dark: tones.base };
  if (pose === "sleep")
    return (
      <>
        <Shape d="M64 146L56 172L68 176L76 150Z" tones={flap} />
        <Shape d="M176 146L184 172L172 176L164 150Z" tones={flap} />
      </>
    );
  return (
    <>
      <Shape d="M64 146L38 158L46 172L74 158Z" tones={flap} />
      {pose === "failed" ? (
        <Shape d="M176 146L188 174L174 178L164 154Z" tones={flap} />
      ) : (
        <Shape d="M176 146L202 158L194 172L166 158Z" tones={flap} />
      )}
    </>
  );
}

export function PotBack({ pose }: BodyDrawingProps) {
  return (
    <Placed place={inPose(POT_PLACE, pose)}>
      <PotPlant pose={pose} />
      <path
        d="M66 174Q72 160 120 160Q168 160 174 174Q168 188 120 188Q72 188 66 174Z"
        fill={SOIL.base}
        stroke={INK}
        strokeWidth={5}
      />
      <Limb d="M120 178V136" tones={pose === "failed" ? DRY : LEAF} width={13} />
    </Placed>
  );
}

export function PotFront({ pose, tones }: BodyDrawingProps) {
  const chin = inPose<Point>(
    { wait: { x: 0, y: 0 }, sleep: { x: -6, y: 6 }, failed: { x: 10, y: 8 } },
    pose
  );
  return (
    <Placed place={inPose(POT_PLACE, pose)}>
      {/* The leaves below the flower hold the chin of each head. */}
      <g transform={`translate(${chin.x} ${chin.y})`}>
        <Shape
          d="M78 142Q94 142 103 150Q110 143 120 141Q130 143 137 150Q146 142 162 142Q156 163 120 166Q84 163 78 142Z"
          tones={pose === "failed" ? DRY : LEAF}
        />
      </g>
      <Shape d="M74 186H166L157 218Q155 226 146 226H94Q85 226 83 218Z" tones={tones} />
      <Shape
        d="M62 174Q120 190 178 174V188Q178 194 170 195Q120 204 70 195Q62 194 62 188Z"
        tones={{ ...tones, base: tones.light, dark: tones.base }}
      />
      {pose === "failed" ? <Crack d="M92 184l8 9-8 7 10 8-6 9" /> : null}
      {pose === "work" ? <Desk at={POT_LAPTOP} /> : null}
    </Placed>
  );
}

/** The leaves are the arms: one goes up to ask, and a flower opens when the work is done. */
function PotPlant({ pose }: { pose: BodyPose }) {
  const left = <Shape d="M108 172Q92 140 40 142Q48 178 108 172Z" tones={LEAF} />;
  if (pose === "failed")
    return (
      <>
        <Shape d="M100 172Q62 160 34 190Q58 206 100 172Z" tones={DRY} />
        <Shape d="M140 172Q178 160 206 190Q182 206 140 172Z" tones={DRY} />
      </>
    );
  if (pose === "sleep")
    return (
      <>
        <Shape d="M96 176Q58 172 46 206Q74 212 96 176Z" tones={LEAF} />
        <Shape d="M144 176Q182 172 194 206Q166 212 144 176Z" tones={LEAF} />
      </>
    );
  if (pose === "ask")
    return (
      <>
        {left}
        <Limb d="M130 174Q190 176 198 116" tones={LEAF} width={9} />
        <Shape d="M198 126Q160 98 198 48Q236 96 198 126Z" tones={LEAF}>
          <path d="M198 120V74" {...thin} />
        </Shape>
      </>
    );
  if (pose === "done")
    return (
      <>
        {left}
        <Limb d="M130 174Q178 182 192 150" tones={LEAF} width={9} />
        <Flower x={196} y={136} />
      </>
    );
  return (
    <>
      {left}
      <Shape d="M132 172Q148 140 200 142Q192 178 132 172Z" tones={LEAF} />
    </>
  );
}

function Flower({ x, y }: Point) {
  return (
    <g transform={`translate(${x} ${y})`}>
      {[0, 72, 144, 216, 288].map(turn => (
        <circle
          cx={0}
          cy={-14}
          fill={PETAL.base}
          key={turn}
          r={10}
          stroke={INK}
          strokeWidth={5}
          transform={`rotate(${turn})`}
        />
      ))}
      {[0, 72, 144, 216, 288].map(turn => (
        <circle cx={0} cy={-13} fill={PETAL.base} key={turn} r={8} transform={`rotate(${turn})`} />
      ))}
      <circle fill={GOLD.base} r={8.5} stroke={INK} strokeWidth={4} />
    </g>
  );
}

export function SpringBack({ pose, tones }: BodyDrawingProps) {
  const chin = inPose(SPRING_CHIN, pose);
  return (
    <Placed place={inPose(SPRING_PLACE, pose)}>
      <Shape d="M68 178L46 128H66L86 176Z" tones={inside(tones)} />
      <path d="M68 178V166H172V178Z" fill={tones.dark} stroke={INK} strokeWidth={5} />
      {pose === "sleep" ? null : (
        <>
          <Coil bottom={{ x: 120, y: 182 }} top={{ x: chin.x, y: chin.y + 8 }} />
          <ellipse
            cx={chin.x}
            cy={chin.y - 9}
            fill={tones.dark}
            rx={35}
            ry={11}
            stroke={INK}
            strokeWidth={5}
            transform={pose === "failed" ? `rotate(22 ${chin.x} ${chin.y})` : undefined}
          />
        </>
      )}
    </Placed>
  );
}

export function SpringFront({ pose, tones }: BodyDrawingProps) {
  const chin = inPose(SPRING_CHIN, pose);
  return (
    <Placed place={inPose(SPRING_PLACE, pose)}>
      {pose === "sleep" ? null : (
        <g transform={`translate(${chin.x} ${chin.y}) rotate(${pose === "failed" ? 22 : 0})`}>
          <Shape
            d="M-34-12Q0 0 34-12Q42-6 36 4Q24 14 0 14Q-24 14-36 4Q-42-6-34-12Z"
            tones={{ ...tones, base: tones.light, dark: tones.base }}
          />
        </g>
      )}
      <SpringHand pose={pose} />
      <Limb d="M172 206H192V194" tones={STEEL} width={6} />
      <circle cx={192} cy={188} fill={RED.base} r={8.5} stroke={INK} strokeWidth={5} />
      <Shape d="M66 174H174V221Q174 226 169 226H71Q66 226 66 221Z" tones={tones}>
        <path d="M66 185H174M66 215H174" stroke={GOLD.base} strokeWidth={6} />
      </Shape>
      <path
        d="M87 191l3 6 6 1-4 5 1 6-6-3-6 3 1-6-4-5 6-1zM153 191l3 6 6 1-4 5 1 6-6-3-6 3 1-6-4-5 6-1z"
        fill="#fff8ea"
      />
      {pose === "failed" ? <Crack d="M136 176l5 8-7 7 8 8-6 8" /> : null}
      {pose === "work" ? <Desk at={SPRING_LAPTOP} /> : null}
    </Placed>
  );
}

/** A steel spring from the box to the head. It bends with the head. */
function Coil({
  bottom,
  top,
  half = 19,
  turns = 3,
}: {
  bottom: Point;
  top: Point;
  half?: number;
  turns?: number;
}) {
  const steps = turns * 2;
  const points = Array.from({ length: steps + 1 }, (_, i) => {
    const part = i / steps;
    const side = i % 2 === 0 ? -half : half;
    return `${bottom.x + (top.x - bottom.x) * part + side} ${bottom.y + (top.y - bottom.y) * part}`;
  });
  return <Limb d={`M${points.join("L")}`} tones={STEEL} width={6} />;
}

/** A second spring brings a hand out of the box. */
function SpringHand({ pose }: { pose: BodyPose }) {
  if (pose !== "ask" && pose !== "done") return null;
  const hand = pose === "ask" ? { x: 195, y: 84 } : { x: 196, y: 142 };
  return (
    <>
      <Coil
        bottom={{ x: 160, y: 178 }}
        half={9}
        top={{ x: hand.x, y: hand.y + 16 }}
        turns={pose === "ask" ? 4 : 2}
      />
      {pose === "ask" ? <OpenHand turn={8} {...hand} /> : <ThumbUp {...hand} />}
    </>
  );
}
