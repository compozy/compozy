/**
 * One seat: what stands behind the character, the character, what stands in front of it, and the
 * real button over it. Seat art has its origin (0, 0) on the ground point of the seat.
 */
import { useLocale } from "@compozy/i18n/react";

import { StateGlyph } from "@compozy/ui";

import { FOOT, GROUP_SIZE } from "../characters/poses";
import { SessionFigure } from "../characters/session-figure";
import type { Detail, FleetSnapshot, PlacePlan } from "../contract";
import { seatLabel } from "./describe";
import { isDrawn, type SceneSeat } from "./scene";
import type { StagedPlaceStyle } from "./stage-options";

/** Where each member of a folded crowd stands, in shares of its own size. */
const CROWD_SPOTS: Readonly<Record<number, readonly { x: number; y: number }[]>> = {
  1: [{ x: 0, y: 0 }],
  2: [
    { x: 0.24, y: -0.05 },
    { x: -0.24, y: 0.04 },
  ],
  3: [
    { x: 0, y: -0.1 },
    { x: -0.42, y: 0.06 },
    { x: 0.42, y: 0.06 },
  ],
};

/** The button covers the body, not the empty corners of the sprite. */
const HIT_WIDTH = 0.72;
const HIT_HEIGHT = 0.86;

function Standing({ seat, far, still }: { seat: SceneSeat; far: boolean; still: boolean }) {
  return (
    <SessionFigure
      className="absolute"
      crown={seat.crown}
      far={far}
      online={seat.online}
      session={seat.session}
      size={seat.size}
      still={still}
      style={{ left: -seat.size * FOOT.x, top: seat.feet.y - seat.ground.y - seat.size * FOOT.y }}
    />
  );
}

function Crowd({ seat }: { seat: SceneSeat }) {
  return seat.crowd.map((session, index) => {
    const spot = CROWD_SPOTS[seat.crowd.length]![index]!;
    return (
      <SessionFigure
        className="absolute"
        key={session.id}
        online={seat.online}
        session={session}
        size={GROUP_SIZE}
        still
        style={{
          left: GROUP_SIZE * (spot.x - FOOT.x),
          top: seat.feet.y - seat.ground.y + GROUP_SIZE * (spot.y - FOOT.y),
        }}
      />
    );
  });
}

/**
 * Far away a child is one dot that shows its state. Trouble keeps its own mark. Farther away the
 * leaders are dots too, and a session that needs the owner is an amber dot under its mark.
 */
function FarDot({ seat }: { seat: SceneSeat }) {
  if (seat.session.state === "failed") {
    return (
      <span className="fv-far" style={{ top: seat.feet.y - seat.ground.y }}>
        <span className="grid size-4.5 place-items-center rounded-pill bg-elevated">
          <StateGlyph state="failed" still />
        </span>
      </span>
    );
  }
  return (
    <span className="fv-far" style={{ top: seat.feet.y - seat.ground.y }}>
      <span
        className="fv-dot"
        data-group={seat.seat.kind === "group" || undefined}
        data-leader={seat.seat.kind === "leader" || undefined}
        data-state={seat.session.state}
      />
    </span>
  );
}

export interface SeatViewProps {
  snapshot: FleetSnapshot;
  plan: PlacePlan;
  seat: SceneSeat;
  style: StagedPlaceStyle;
  detail: Detail;
  still: boolean;
  /** False when the characters are too small to read. Then every seat is a dot. */
  hasArt: boolean;
  /** The keyboard focus is here. A step of the pill moves it too. */
  focused: boolean;
  /** The one seat of the map that Tab reaches. */
  tabStop: boolean;
  selected: boolean;
}

export function SeatView({
  snapshot,
  plan,
  seat,
  style,
  detail,
  still,
  hasArt,
  focused,
  tabStop,
  selected,
}: SeatViewProps) {
  const locale = useLocale();
  const { SeatBack, SeatFront } = style;
  const art = { plan, seat: seat.seat, session: seat.session, detail };
  const asks = seat.session.state === "needs_you";
  const leader = seat.seat.kind === "leader";
  const dot = !hasArt || (detail === "far" && !leader && !asks);
  const lift = seat.feet.y - seat.ground.y;
  return (
    <div
      className="fv-seat"
      data-root={seat.rootId}
      data-state={seat.session.state}
      style={{ left: seat.ground.x, top: seat.ground.y }}
    >
      <SeatBack {...art} />
      {asks ? <span className="fv-ring" style={{ top: lift, width: seat.size * 1.05 }} /> : null}
      {!isDrawn(seat, detail) ? null : dot ? (
        <FarDot seat={seat} />
      ) : seat.seat.kind === "group" ? (
        <Crowd seat={seat} />
      ) : (
        <Standing far={detail === "far"} seat={seat} still={still && !asks} />
      )}
      <SeatFront {...art} />
      <button
        aria-label={seatLabel(snapshot, seat, locale)}
        aria-pressed={selected}
        className="fv-hit"
        data-focused={focused || undefined}
        data-seat={seat.id}
        data-sessions={seat.seat.sessionIds.length}
        style={{
          left: (-seat.size * HIT_WIDTH) / 2,
          top: lift - seat.size * HIT_HEIGHT + seat.size * (1 - FOOT.y),
          width: seat.size * HIT_WIDTH,
          height: seat.size * HIT_HEIGHT,
        }}
        tabIndex={tabStop ? 0 : -1}
        type="button"
      />
    </div>
  );
}
