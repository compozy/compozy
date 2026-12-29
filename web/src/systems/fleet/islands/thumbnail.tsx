/** A small island for the style menu. It is the real drawing with one family on it. */
import { Character } from "../characters/character";
import { CHILD_SIZE, FOOT, LEADER_SIZE, type CharacterPose } from "../characters/poses";
import type { FleetComputer, PlacePlan, Seat, Species } from "../contract";
import { metrics, project, SEAT_PITCH } from "./geometry";
import { buildIsland } from "./island";
import { IslandArt } from "./land";

const COMPUTER: FleetComputer = {
  id: "local",
  name: "",
  device: "macbook",
  model: "",
  link: "online",
};

const START = (metrics.minPlace.width - SEAT_PITCH * 2) / 2;
const near = START + SEAT_PITCH / 2;
const away = near + SEAT_PITCH;

const seat = (id: string, u: number, v: number, level: number): Seat => ({
  id,
  kind: level > 0 ? "leader" : "child",
  at: { u, v, level },
  sessionIds: [id],
  parentSeatId: level > 0 ? null : "leader",
  familyId: "family",
});

const SEATS: readonly (Seat & { species: Species; pose: CharacterPose })[] = [
  { ...seat("leader", near, near, 1), species: "robot", pose: "done" },
  { ...seat("left", near, away, 0), species: "monster", pose: "work" },
  { ...seat("right", away, near, 0), species: "worker", pose: "work" },
  { ...seat("front", away, away, 0), species: "visitor", pose: "done" },
];

const PLAN: PlacePlan = {
  computerId: COMPUTER.id,
  ...metrics.minPlace,
  families: [
    {
      id: "family",
      leaderSeatId: "leader",
      seatIds: SEATS.map(({ id }) => id),
      area: { u: START, v: START, width: SEAT_PITCH * 2, depth: SEAT_PITCH * 2 },
    },
  ],
  seats: SEATS,
  origin: { x: 0, y: 0 },
  bounds: { x: 0, y: 0, width: 0, height: 0 },
};

/** The part of the map that the menu shows. Its middle is at zero. */
const VIEW = { top: -150, width: 580, height: 456 };

/** A length of the map in the box of the menu, which is always wider than the view. */
const scaled = (length: number) => `${(length / VIEW.height) * 100}cqh`;

export function IslandThumbnail() {
  return (
    <span className="absolute inset-0 overflow-hidden" style={{ containerType: "size" }}>
      <span className="is-sea" />
      <svg
        aria-hidden="true"
        className="absolute inset-0 size-full"
        viewBox={`${-VIEW.width / 2} ${VIEW.top} ${VIEW.width} ${VIEW.height}`}
      >
        <IslandArt far island={buildIsland(PLAN, COMPUTER)} quiet={false} />
      </svg>
      {SEATS.map(({ id, at, kind, species, pose }) => {
        const size = kind === "leader" ? LEADER_SIZE : CHILD_SIZE;
        const { x, y } = project(at);
        return (
          <Character
            className="absolute"
            crown={kind === "leader"}
            key={id}
            pose={pose}
            species={species}
            still
            style={{
              left: `calc(50% + ${scaled(x - size * FOOT.x)})`,
              top: scaled(y - size * FOOT.y - VIEW.top),
              width: scaled(size),
              height: scaled(size),
            }}
          />
        );
      })}
    </span>
  );
}
