/** Everything the stage draws, in world pixels and in paint order. `buildScene` makes it. */
import type { FigureShape } from "../characters/figure-shape";
import type { Detail, FleetSession, PlacePlan, Seat, WorldPlan } from "../contract";
import type { PlaceLink } from "../layout/links";
import type { Point } from "../layout/curve";
import type { RestMark } from "../layout/rest";
import type { StateCounts } from "../lib/selectors";
import type { Rect } from "./camera";

export interface SceneSeat {
  id: string;
  seat: Seat;
  computerId: string;
  /** The leader, the child, or the first session of a group. */
  session: FleetSession;
  /** The first sessions of a group, for its small crowd. */
  crowd: readonly FleetSession[];
  /** The root of the family across computers. Lights and dims with it. */
  rootId: string;
  crown: boolean;
  /** Its computer answers. */
  online: boolean;
  /** An always-on agent, with its own head and body. */
  agent: boolean;
  /** The space of its figure, in shares of the size. */
  shape: FigureShape;
  /** Far away this home is part of the rest mark of its place. */
  joined: boolean;
  name: string;
  /** The team by state, the leader included. For a crew, only its sessions in this place. */
  counts: StateCounts | null;
  /** The crowd beside a leader. The leader has the name and the counts for both. */
  quiet: boolean;
  /** A second line that always shows, for a session whose parent is not known. */
  note: string | null;
  /** What an always-on agent says about its next check, while it rests or checks. */
  check: string | null;
  /** Ground point. Seat art has its origin here. */
  ground: Point;
  /** Feet of the character: the ground point and the lift of the style. */
  feet: Point;
  size: number;
  nameTop: number;
  /** Paint order inside the place. */
  depth: number;
}

export interface ScenePlace {
  plan: PlacePlan;
  bounds: Rect;
  /** The floor itself, without the air that `bounds` keeps for leaders and walls. */
  floor: Rect;
  /** World pixels of the art above the top corner of the floor. */
  artRise: number;
  seats: readonly SceneSeat[];
  /** The mark that stands for the homes at rest, far away. */
  rest: RestMark | null;
}

export interface Scene {
  world: WorldPlan;
  places: readonly ScenePlace[];
  /** One line for each direction between two places, with its way around everything else. */
  links: readonly PlaceLink[];
  /** World pixels of the widest floor. A character farther outside the view has no node. */
  widest: number;
  /** The seat that shows a session, folded sessions included. */
  seatOf: ReadonlyMap<string, SceneSeat>;
  byId: ReadonlyMap<string, SceneSeat>;
  /** The seats of the sessions that need the owner. */
  asking: readonly SceneSeat[];
}

/** How much wider the faces of a crowd stand, by its number of characters. */
const CROWD_REACH: Readonly<Record<number, number>> = { 2: 0.48, 3: 0.84 };
/** What the crown adds over the head, in shares of the size. */
const CROWN_RISE = 0.2;
/** Without a crown, the air over the head. */
const AIR = 0.02;

function boxAround({ feet, size }: SceneSeat, reach: number, top: number): Rect {
  return {
    x: feet.x - size * reach,
    y: feet.y - size * top,
    width: size * reach * 2,
    height: size * top,
  };
}

/** World rectangle of the drawn character. */
export function bodyRect(seat: SceneSeat): Rect {
  return boxAround(seat, seat.shape.reach - 0.02, seat.shape.top - 0.04);
}

/** World rectangle of the face, or of all faces of a crowd. No name covers it. */
export function faceRect({ shape: { face }, ...seat }: SceneSeat): Rect {
  const width = seat.size * (face.width + (CROWD_REACH[seat.crowd.length] ?? 0));
  return {
    x: seat.feet.x + seat.size * face.x - width / 2,
    y: seat.feet.y - seat.size * face.top,
    width,
    height: seat.size * face.height,
  };
}

/** World rectangle of the character with its crown. No question card touches it. */
export function figureRect(seat: SceneSeat): Rect {
  return boxAround(seat, seat.shape.reach, seat.shape.top + (seat.crown ? CROWN_RISE : AIR));
}

export function headPoint({ feet, size, shape }: SceneSeat): Point {
  return { x: feet.x + size * shape.face.x, y: feet.y - size * shape.top };
}

/** True when the seat has a character or a dot of its own at this detail. */
export function isDrawn(seat: SceneSeat, detail: Detail): boolean {
  return detail !== "far" || !seat.joined;
}

/** The second line of a name, when it has one at this detail. `over`: the pointer is on the seat. */
export function secondLine(seat: SceneSeat, detail: Detail, over = false): string | null {
  if (seat.seat.kind === "group" || seat.counts) return null;
  if (seat.check && (over || detail === "near")) return seat.check;
  if (seat.note && detail !== "far") return seat.note;
  return detail === "near" ? seat.session.activity : null;
}

/** The logo before the name. An agent has its own head as the mark, and a crowd has many providers. */
export function logoOf(seat: SceneSeat): string | null {
  return seat.agent || seat.seat.kind === "group" ? null : seat.session.provider;
}
