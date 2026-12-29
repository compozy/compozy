/** The drawings of the plain floor. */
import type { GroundProps, PlacePlan } from "../contract";
import { Character } from "../characters/character";
import { corners, LEVEL } from "./plain-grid";

const SLAB = 14;
const TONES = ["#b98f63", "#7fa283", "#9579b5", "#7c93ad", "#b7858c", "#8fa06a"];
const ASLEEP = "#4b586e";

const polygon = (points: readonly { x: number; y: number }[], drop = 0) =>
  points.map(point => `${point.x},${point.y + drop}`).join(" ");

function toneOf(plan: PlacePlan): string {
  const sum = [...plan.computerId].reduce((total, letter) => total + letter.charCodeAt(0), 0);
  return TONES[sum % TONES.length]!;
}

function Slab({
  points,
  tone,
  height,
}: {
  points: ReturnType<typeof corners>;
  tone: string;
  height: number;
}) {
  return (
    <>
      <polygon fill={`color-mix(in srgb, ${tone} 62%, black)`} points={polygon(points, height)} />
      <polygon fill={tone} points={polygon(points)} />
    </>
  );
}

export function PlainGround({ plan, computer }: GroundProps) {
  const tone = computer.link === "online" ? toneOf(plan) : ASLEEP;
  return (
    <svg aria-hidden="true" className="absolute overflow-visible" height="1" width="1">
      <Slab height={SLAB} points={corners(0, 0, plan.width, plan.depth)} tone={tone} />
      {plan.seats.map(seat =>
        seat.at.level > 0 ? (
          <Slab
            height={seat.at.level * LEVEL}
            key={seat.id}
            points={corners(seat.at.u - 1, seat.at.v - 1, 2, 2, seat.at.level)}
            tone={`color-mix(in srgb, ${tone} 86%, white)`}
          />
        ) : null
      )}
    </svg>
  );
}

export function PlainBackdrop() {
  return <div className="absolute inset-0 bg-canvas" />;
}

export function PlainThumbnail() {
  return (
    <span className="relative grid size-full place-items-center overflow-hidden bg-canvas">
      <Character crown pose="done" size={64} species="robot" still />
    </span>
  );
}
