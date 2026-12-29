/**
 * The desk of a session. Its screen covers the laptop that a working character holds, so the
 * character works at the desk. A session that needs the owner stands up: only its ring is there.
 *
 * Each change of a session gives new objects to every seat. The drawings below take plain values,
 * so a seat that looks the same is not drawn again.
 */
import type { FleetSessionState, SeatArtProps } from "../contract";
import { art, type ArtName } from "./art";
import { DESK_SPOT } from "./desk-spot";
import { HomeBack, HomeDesk } from "./home";
import { homeThingsOf } from "./home-things";
import { pick } from "./iso";

const DESKS: readonly ArtName[] = ["desk-mug", "desk-papers", "desk-plant", "desk-book"];
/** A sad character sits lower, so only a low screen leaves its face free. */
const LOW_DESKS: readonly ArtName[] = ["desk-mug", "desk-plant"];
const LEADER_DESKS: readonly ArtName[] = ["lead-monitor", "lead-laptop"];
const LOW_LEADER_DESKS: readonly ArtName[] = ["lead-laptop"];
const LAPTOP_DESK = { child: art("desk-mug").height, leader: art("lead-laptop").height };

/** The bag stays below the head, so a sleeping character does not look closed in. */
const BEANBAG = {
  child: { width: 108, height: 66, sink: 15 },
  leader: { width: 135, height: 83, sink: 19 },
} as const;
const RUG = { width: 142, height: 74, drop: 3 };
const TABLE = { width: 54, drop: 17 };

const AWAY: ReadonlySet<FleetSessionState> = new Set(["needs_you", "asleep"]);

interface PictureProps {
  name: ArtName;
  x: number;
  y: number;
  /** World pixels. The size of the art when absent. */
  width?: number;
  height?: number;
}

function Picture({ name, x, y, ...drawn }: PictureProps) {
  const { url, ...size } = art(name);
  const { width, height } = { ...size, ...drawn };
  return (
    <img
      alt=""
      className="of-art"
      decoding="async"
      draggable={false}
      height={height}
      src={url}
      style={{ left: x, top: y, width, height }}
      width={width}
    />
  );
}

const isPaused = (session: SeatArtProps["session"]) =>
  session.alwaysOn?.pausedReason !== undefined;

/** The first letter of a name, for a small sign. The stage writes the whole name. */
const letterOf = (title: string) => [...title][0]?.toLocaleUpperCase() ?? "";

export function OfficeSeatBack({ plan, seat, session, detail }: SeatArtProps) {
  if (seat.home) {
    return (
      <HomeBack
        computerId={session.computerId}
        far={detail === "far"}
        letter={letterOf(session.title)}
        object={homeThingsOf(plan, seat.id).object}
        paused={isPaused(session)}
      />
    );
  }
  if (detail === "far") return null;
  if (seat.kind === "group") {
    return (
      <span
        className="of-rug"
        style={{
          left: -RUG.width / 2,
          top: RUG.drop - RUG.height / 2,
          width: RUG.width,
          height: RUG.height,
        }}
      />
    );
  }
  if (session.state !== "asleep") return null;
  const { width, height, sink } = BEANBAG[seat.kind];
  return <Picture height={height} name="beanbag" width={width} x={-width / 2} y={sink - height} />;
}

export function OfficeSeatFront({ plan, seat, session, detail }: SeatArtProps) {
  if (detail === "far") return null;
  if (seat.home) {
    return <HomeDesk name={homeThingsOf(plan, seat.id).desk} paused={isPaused(session)} />;
  }
  if (seat.kind === "group") {
    const { width, height } = art("table");
    const drawn = (height * TABLE.width) / width;
    return (
      <Picture
        height={drawn}
        name="table"
        width={TABLE.width}
        x={-TABLE.width / 2}
        y={TABLE.drop - drawn}
      />
    );
  }
  if (AWAY.has(session.state)) return null;
  const low = session.state === "failed";
  const leader = seat.kind === "leader";
  const desks = leader ? (low ? LOW_LEADER_DESKS : LEADER_DESKS) : low ? LOW_DESKS : DESKS;
  const name = pick(desks, seat.id);
  const spot = DESK_SPOT[seat.kind];
  return <Picture name={name} x={spot.x} y={spot.y + LAPTOP_DESK[seat.kind] - art(name).height} />;
}
