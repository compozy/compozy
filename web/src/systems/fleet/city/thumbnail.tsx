/** A small still block for the style picker, drawn with the art of the style. */
import type { FleetComputer, FleetSession, PlacePlan, Seat } from "../contract";
import { Character } from "../characters/character";
import { CHILD_SIZE, FOOT, LEADER_SIZE } from "../characters/poses";
import { CityBlock } from "./block";
import { BuildingBack } from "./building";
import { metrics, project } from "./geometry";

const COMPUTER: FleetComputer = {
  id: "local",
  name: "",
  device: "macbook",
  model: "",
  link: "online",
};
const { width, depth } = metrics.minPlace;
const PITCH = metrics.seatPitch.u;
const FIRST = metrics.margin + PITCH / 2;

const seatAt = (id: string, kind: Seat["kind"], col: number, row: number): Seat => ({
  id,
  kind,
  at: { u: FIRST + col * PITCH, v: FIRST + row * PITCH, level: kind === "leader" ? 1 : 0 },
  sessionIds: [id],
  parentSeatId: null,
  familyId: "sample",
});

const SEATS = [
  seatAt("sample-0", "leader", 0, 0),
  seatAt("sample-1", "child", 0, 1),
  seatAt("sample-2", "child", 1, 0),
  seatAt("sample-3", "child", 1, 1),
];

const PLAN: PlacePlan = {
  computerId: COMPUTER.id,
  width,
  depth,
  families: [],
  seats: SEATS,
  origin: { x: 0, y: 0 },
  bounds: { x: 0, y: 0, width: 0, height: 0 },
};

const SESSION: FleetSession = {
  id: "sample",
  title: "",
  computerId: COMPUTER.id,
  parentId: null,
  project: "",
  provider: "claude",
  species: "robot",
  state: "working",
  activity: "",
  startedAt: "",
};

const CAST = ["robot", "monster", "worker", "robot"] as const;

/** The height of the map that the menu shows. */
const VIEW_HEIGHT = 376;
/** The box height divided by the view height. The angle removes the unit of the two lengths. */
const FIT = `scale(tan(atan2(100cqh, ${VIEW_HEIGHT}px)))`;

export function CityThumbnail() {
  return (
    <span className="absolute inset-0 overflow-hidden" style={{ containerType: "size" }}>
      <span className="city-plane" />
      <span className="absolute top-[41%] left-1/2 block" style={{ transform: FIT }}>
        <CityBlock computer={COMPUTER} detail="far" plan={PLAN} />
        {SEATS.map((seat, index) => {
          const { x, y } = project(seat.at);
          const size = seat.kind === "leader" ? LEADER_SIZE : CHILD_SIZE;
          return (
            <span className="absolute" key={seat.id} style={{ left: x, top: y }}>
              <BuildingBack detail="mid" plan={PLAN} seat={seat} session={SESSION} />
              <Character
                className="absolute"
                crown={seat.kind === "leader"}
                pose="work"
                size={size}
                species={CAST[index]!}
                still
                style={{ left: -size * FOOT.x, top: -size * FOOT.y }}
              />
            </span>
          );
        })}
      </span>
    </span>
  );
}
