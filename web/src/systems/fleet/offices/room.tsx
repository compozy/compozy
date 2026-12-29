/** One computer: a small open office, seen from above at an angle. */
import { memo, type CSSProperties } from "react";

import type { GroundProps } from "../contract";
import { art } from "./art";
import { DESK_SPOT, FIRST_DESK } from "./desk-spot";
import { Carpets, Fences, Slab, Walls } from "./floor";
import { FloorPattern } from "./floor-pattern";
import { isSameGround } from "./ground-key";
import { HomeFloor } from "./home";
import { at, LEVEL } from "./iso";
import { Platform } from "./platform";
import { DoorMat, FloorThings, RugArt, WallThings } from "./props";
import { QuietLoops } from "./quiet-loops";
import { sceneryOf, type Scenery } from "./scenery";
import { toneOf } from "./tones";
import { WallFinish } from "./wall-finish";
import { RoomWindow, WindowLight } from "./windows";

function FreeDesk() {
  const { url, width, height } = art("lead-laptop");
  const { x, y } = at(FIRST_DESK.u, FIRST_DESK.v, FIRST_DESK.level * LEVEL);
  return (
    <>
      <Platform seat={FIRST_DESK} steps />
      <image
        className="of-prop"
        height={height}
        href={url}
        width={width}
        x={x + DESK_SPOT.leader.x + width / 5}
        y={y + DESK_SPOT.leader.y}
      />
    </>
  );
}

interface DressProps {
  plan: GroundProps["plan"];
  scenery: Scenery;
  far: boolean;
}

/** What lies flat on the floor. */
function Flat({ plan, scenery: { character, floor, walls }, far }: DressProps) {
  return (
    <>
      {far ? null : <FloorPattern depth={plan.depth} name={character.floor} width={plan.width} />}
      <Carpets bare={far} plan={plan} />
      {far
        ? null
        : walls.windows.map(pane => <WindowLight key={`${pane.side}:${pane.from}`} pane={pane} />)}
      {far || !walls.door ? null : <DoorMat door={walls.door} />}
      {floor.rugs.map(rug => (
        <RugArt far={far} key={`${rug.u}:${rug.v}`} rug={rug} />
      ))}
    </>
  );
}

/** What stands or hangs. From far only the large things stay. */
function Things({ plan, scenery: { character, view, floor, walls }, far }: DressProps) {
  const { width, depth, computerId } = plan;
  return (
    <>
      {far ? null : (
        <>
          <WallFinish length={depth} name={character.finish} seed={computerId} side="left" />
          <WallFinish length={width} name={character.finish} seed={computerId} side="right" />
        </>
      )}
      {walls.windows.map(pane => (
        <RoomWindow
          far={far}
          key={`${pane.side}:${pane.from}`}
          kind={character.window}
          pane={pane}
          view={view}
        />
      ))}
      <g className="of-things">
        {walls.door ? <WallThings things={[walls.door]} /> : null}
        {far ? null : <WallThings things={walls.things} />}
        <FloorThings
          things={
            far ? floor.kits : [...walls.along, ...floor.kits, ...floor.planters, ...floor.small]
          }
        />
      </g>
    </>
  );
}

function RoomArt({ plan, computer, detail }: GroundProps) {
  const { width, depth, computerId } = plan;
  const far = detail === "far";
  const empty = plan.seats.length === 0;
  const scenery = sceneryOf(plan);
  const { walls, floor, character } = scenery;
  // From the back to the front: a platform never covers the floor of a home in front of it.
  const raised = plan.seats
    .filter(seat => seat.home || seat.at.level > 0)
    .sort((a, b) => a.at.u + a.at.v - (b.at.u + b.at.v));
  return (
    <>
      <svg
        aria-hidden="true"
        className="of-room"
        data-far={far || undefined}
        data-link={computer.link}
        data-tone={toneOf(computerId)}
        height="1"
        style={{ "--of-h2": character.rugHue } as CSSProperties}
        width="1"
      >
        <Slab depth={depth} width={width} />
        <Flat far={far} plan={plan} scenery={scenery} />
        <Walls depth={depth} far={far} width={width} />
        <Things far={far} plan={plan} scenery={scenery} />
        {raised.map(seat =>
          seat.home ? (
            <HomeFloor key={seat.id} seat={seat.at} />
          ) : (
            <Platform key={seat.id} seat={seat.at} steps={!far} />
          )
        )}
        {empty ? <FreeDesk /> : null}
        {far ? null : <Fences depth={depth} width={width} />}
      </svg>
      {far || computer.link !== "online" ? null : (
        <QuietLoops things={[...walls.along, ...floor.kits]} />
      )}
    </>
  );
}

/** The stage gives new objects for each step of the camera and each change of a session. */
function isSameRoom(before: GroundProps, after: GroundProps): boolean {
  return (
    (before.detail === "far") === (after.detail === "far") &&
    before.computer.link === after.computer.link &&
    isSameGround(before.plan, after.plan)
  );
}

export const Room = memo(RoomArt, isSameRoom);
