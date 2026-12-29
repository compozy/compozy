/** The still picture of one office for the style menu. */
import { Character } from "../characters/character";
import { art, type ArtName } from "./art";
import { Fences, Slab, Walls } from "./floor";
import { FloorPattern } from "./floor-pattern";
import { at, LEVEL } from "./iso";
import { Platform } from "./platform";
import { FloorThings, WallThings } from "./props";
import { DESK_SPOT } from "./desk-spot";
import type { Placed, WallThing } from "./wall-plan";
import { WallFinish } from "./wall-finish";
import { RoomWindow } from "./windows";
import "./offices.css";
import "./scenery.css";

const ROOM = { width: 6, depth: 6 };
const LEADER = { u: 1.9, v: 1.9, level: 0.6 };
const CHILDREN = [
  { u: 1.9, v: 4.4, species: "monster", desk: "desk-mug" },
  { u: 4.4, v: 1.9, species: "worker", desk: "desk-plant" },
] as const;
const WINDOWS: readonly WallThing[] = [
  { side: "left", from: 3.1, to: 4.7, low: 31, high: 85 },
  { side: "right", from: 4.2, to: 5.8, low: 31, high: 85 },
];
const PICTURE: WallThing = {
  side: "right",
  name: "w-picture",
  from: 2.8,
  to: 4,
  low: 43,
  high: 81,
};
const THINGS: readonly Placed[] = [
  { name: "f-planter", u: 0.06, v: 3.1, turned: false },
  { name: "plant-tall", u: 5.2, v: 0.2, turned: false },
  { name: "k-cushions", u: 3.7, v: 3.7, turned: false },
];
const LEADER_SIZE = 120;
const CHILD_SIZE = 96;
const FEET = 0.9375;

interface DeskProps {
  x: number;
  y: number;
  name: ArtName;
  kind: "leader" | "child";
}

function Desk({ x, y, name, kind }: DeskProps) {
  const { url, width, height } = art(name);
  return (
    <img
      alt=""
      className="of-art"
      src={url}
      style={{ left: x + DESK_SPOT[kind].x, top: y + DESK_SPOT[kind].y, width, height }}
    />
  );
}

export function OfficesThumbnail() {
  const lead = at(LEADER.u, LEADER.v, LEADER.level * LEVEL);
  return (
    <span className="of-thumb">
      <span className="of-backdrop" />
      <span className="of-thumb-room">
        <svg aria-hidden="true" className="of-room" data-tone="sand" height="1" width="1">
          <Slab {...ROOM} />
          <FloorPattern {...ROOM} name="planks" />
          <Walls {...ROOM} />
          <WallFinish length={ROOM.depth} name="panel" seed="thumbnail" side="left" />
          <WallFinish length={ROOM.width} name="panel" seed="thumbnail" side="right" />
          {WINDOWS.map(pane => (
            <RoomWindow far={false} key={pane.side} kind="grid" pane={pane} view="hills" />
          ))}
          <WallThings things={[PICTURE]} />
          <FloorThings things={THINGS} />
          <Platform seat={LEADER} steps />
          <Fences {...ROOM} />
        </svg>
        <Character
          className="absolute"
          crown
          pose="work"
          size={LEADER_SIZE}
          species="robot"
          still
          style={{ left: lead.x - LEADER_SIZE / 2, top: lead.y - LEADER_SIZE * FEET }}
        />
        <Desk kind="leader" name="lead-laptop" x={lead.x} y={lead.y} />
        {CHILDREN.map(({ u, v, species, desk }) => {
          const { x, y } = at(u, v);
          return (
            <span key={species}>
              <Character
                className="absolute"
                pose="work"
                size={CHILD_SIZE}
                species={species}
                still
                style={{ left: x - CHILD_SIZE / 2, top: y - CHILD_SIZE * FEET }}
              />
              <Desk kind="child" name={desk} x={x} y={y} />
            </span>
          );
        })}
      </span>
    </span>
  );
}
