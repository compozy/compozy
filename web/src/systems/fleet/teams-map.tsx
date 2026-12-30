/** The map with one place for each team, and the rooms behind the teams. */
import * as m from "@compozy/i18n/messages/fleet";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useEffectEvent, useRef, useState } from "react";

import { RoomTrail } from "./chrome/room-trail";
import type { PlaceMetrics } from "./contract";
import type { FleetMapProps } from "./fleet-map";
import { groupKindOf } from "./layout/ids";
import { leadsTeam, roomKey, roomsAbove, roomSnapshot, type MapRoom } from "./lib/rooms";
import { needsYou } from "./lib/selectors";
import { SizedMap, type SizedMapProps } from "./sized-map";
import { Camera } from "./stage/camera";
import type { SceneSeat } from "./stage/scene";
import type { StagedPlaceStyle } from "./stage/stage-options";
import "./room.css";

type Show = NonNullable<PlaceMetrics["show"]>;

const styles = new WeakMap<StagedPlaceStyle, Map<Show, StagedPlaceStyle>>();

/** The same object for the same view, because the scene starts again for another style. */
function styleFor(style: StagedPlaceStyle, show: Show): StagedPlaceStyle {
  const known = styles.get(style) ?? new Map<Show, StagedPlaceStyle>();
  styles.set(style, known);
  const same = known.get(show);
  if (same) return same;
  const next = { ...style, metrics: { ...style.metrics, show } };
  known.set(show, next);
  return next;
}

export interface TeamsMapProps
  extends
    Omit<SizedMapProps, "onPick" | "onPickGroup" | "onLeave" | "trail">,
    Pick<FleetMapProps, "room" | "onOpenRoom"> {}

export function TeamsMap(props: TeamsMapProps) {
  // The keys stay where they are until the owner goes to a room or comes back.
  const [moved, setMoved] = useState(false);
  const onOpenRoom = (room: MapRoom | null) => {
    setMoved(true);
    props.onOpenRoom(room);
  };
  return <Room {...props} key={roomKey(props.room)} onOpenRoom={onOpenRoom} takesFocus={moved} />;
}

interface RoomProps extends TeamsMapProps {
  takesFocus: boolean;
}

function Room({ room, onOpenRoom, takesFocus, snapshot, camera, style, ...map }: RoomProps) {
  const locale = useLocale();
  const ref = useRef<HTMLDivElement>(null);
  // The map keeps its own view while the owner is in a room.
  const [roomCamera] = useState(() => new Camera());
  const { selectedSessionId, onOpenSession } = map;
  const words = {
    finished: m.fleet_room_finished({}, { locale }),
    resting: m.fleet_room_resting({}, { locale }),
    leaderless: m.fleet_room_leaderless({}, { locale }),
  };
  const shown = room ? roomSnapshot(snapshot, room, words) : snapshot;
  const show = room === null ? "teams" : room.kind === "team" ? "room" : "list";
  const asksOutside = needsYou(snapshot).length - needsYou(shown).length;

  // The character that opened the room is gone, so the keys go to the new map.
  const takeFocus = useEffectEvent(() => {
    if (!takesFocus) return;
    ref.current?.querySelector<HTMLElement>(".fv-stage")?.focus({ preventScroll: true });
  });
  useEffect(() => takeFocus(), []);

  const onPick = (sessionId: string | null) => {
    if (sessionId && leadsTeam(snapshot, room, sessionId)) onOpenRoom({ kind: "team", sessionId });
    else onOpenSession(sessionId);
  };
  const onPickGroup = (group: SceneSeat, leader: SceneSeat | null) => {
    const kind = groupKindOf(group.id);
    const { computerId } = group;
    // The leader of a crew is on another computer, or the map does not have it.
    const leaderId = leader?.session.id ?? group.session.parentId;
    if (kind === "team" && leaderId) onOpenRoom({ kind: "team", sessionId: leaderId });
    else if (kind === "rest") onOpenRoom({ kind: "resting", computerId });
    else if (kind === "done" && !leader) onOpenRoom({ kind: "finished", computerId });
    else return false;
    return true;
  };
  const onLeave = () => {
    if (selectedSessionId) onOpenSession(null);
    else if (room) onOpenRoom(roomsAbove(snapshot, room).at(-1) ?? null);
  };

  return (
    <div className="fv-room absolute inset-0" ref={ref}>
      <SizedMap
        {...map}
        camera={room ? roomCamera : camera}
        onLeave={onLeave}
        onPick={onPick}
        onPickGroup={onPickGroup}
        snapshot={shown}
        style={styleFor(style, show)}
        trail={
          room ? (
            <RoomTrail
              asksOutside={asksOutside}
              onOpen={onOpenRoom}
              room={room}
              snapshot={snapshot}
              title={words}
            />
          ) : null
        }
      />
    </div>
  );
}
