/** The building under one character: its roof is the seat. */
import type { SeatArtProps } from "../contract";
import { ownerIdOf } from "../layout/ids";
import { drawnPlan, type DrawnPlan } from "./drawn-plan";
import { project } from "./geometry";
import { HomeBack } from "./home";
import { buildingTone, type Tone } from "./palette";
import { CityProp } from "./prop";
import { roofsOf } from "./roofs";
import { sceneryOf } from "./scenery";
import { buildingOf } from "./sprites";
import { Traffic } from "./traffic-art";
import { blocksOf } from "./view";

export function BuildingBack({ plan, seat, session, detail }: SeatArtProps) {
  const far = detail === "far";
  if (seat.home) {
    const dark = session.alwaysOn?.pausedReason !== undefined || session.state === "asleep";
    return (
      <HomeBack far={far} id={ownerIdOf(session)} tone={dark ? "night" : buildingTone(session)} />
    );
  }
  return (
    <SquareBack
      far={far}
      id={seat.id}
      level={seat.at.level}
      plan={drawnPlan(plan)}
      tone={buildingTone(session)}
    />
  );
}

interface SquareBackProps {
  plan: DrawnPlan;
  id: string;
  level: number;
  tone: Tone;
  far: boolean;
}

function SquareBack({ plan, id, level, tone, far }: SquareBackProps) {
  const { url, box, clip } = buildingOf(id, level, tone, far);
  const things = far ? [] : (roofsOf(plan).get(id) ?? []);
  return (
    <span className="city-things" data-tone={tone}>
      <img
        alt=""
        className="city-prop"
        decoding="async"
        draggable={false}
        src={url}
        style={{ ...box, clipPath: clip }}
      />
      {things.map(({ corner, name, at }) => (
        <CityProp at={at} key={corner} name={name} night={tone === "night"} />
      ))}
    </span>
  );
}

/** Everything that stands before this building and behind the next one. */
export function BuildingFront({ plan, seat, session, detail }: SeatArtProps) {
  const { x, y } = project(seat.at);
  return (
    <StreetFront
      far={detail === "far"}
      id={seat.id}
      night={session.state === "asleep"}
      plan={drawnPlan(plan)}
      x={x}
      y={y}
    />
  );
}

interface StreetFrontProps {
  plan: DrawnPlan;
  id: string;
  /** The ground point of the seat. The things have their places from the corner of the block. */
  x: number;
  y: number;
  night: boolean;
  far: boolean;
}

function StreetFront({ plan, id, x, y, night, far }: StreetFrontProps) {
  const things = (sceneryOf(plan).bySeat.get(id) ?? []).filter(item => !far || item.tall);
  const last = !far && blocksOf(plan).at(-1)?.seat.id === id;
  if (things.length === 0 && !last) return null;
  return (
    <span
      className={far ? "city-things" : "city-things city-scenery"}
      data-tone={night ? "night" : undefined}
      style={{ left: -x, top: -y }}
    >
      {things.map(({ key, ...item }) => (
        <CityProp far={far} key={key} {...item} night={night} />
      ))}
      {last ? <Traffic night={night} plan={plan} /> : null}
    </span>
  );
}
