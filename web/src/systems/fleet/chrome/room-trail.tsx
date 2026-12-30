/** The way back from a room: the map, the teams above this one, and the name of this room. */
import * as m from "@compozy/i18n/messages/fleet";
import { useLocale } from "@compozy/i18n/react";
import { ArrowLeft, ChevronRight } from "@compozy/ui/icons";

import { Button, Pill } from "@compozy/ui";

import type { FleetSnapshot } from "../contract";
import { roomKey, roomsAbove, roomTitle, type MapRoom, type RoomWords } from "../lib/rooms";

export interface RoomTrailProps {
  /** The whole map, not only the room. */
  snapshot: FleetSnapshot;
  room: MapRoom;
  title: RoomWords;
  /** Sessions that need the owner and are not in this room. */
  asksOutside: number;
  onOpen: (room: MapRoom | null) => void;
}

export function RoomTrail({ snapshot, room, title, asksOutside, onOpen }: RoomTrailProps) {
  const locale = useLocale();
  return (
    <nav
      aria-label={m.fleet_room_path({}, { locale })}
      className="flex min-h-8 max-w-full min-w-0 flex-wrap items-center gap-0.5 rounded-lg bg-elevated pr-3 pl-0.5 shadow-overlay"
      data-fv-chrome=""
    >
      <Button
        aria-label={m.fleet_room_back_label({}, { locale })}
        onClick={() => onOpen(null)}
        size="sm"
        type="button"
        variant="ghost"
      >
        <ArrowLeft aria-hidden="true" data-icon="inline-start" />
        {m.fleet_room_back({}, { locale })}
        <Pill.Count count={asksOutside} />
      </Button>
      {roomsAbove(snapshot, room).map(above => (
        <span className="flex min-w-0 items-center gap-0.5" key={roomKey(above)}>
          <ChevronRight aria-hidden="true" className="size-3.5 shrink-0 text-faint" />
          <Button
            className="min-w-0"
            onClick={() => onOpen(above)}
            size="sm"
            type="button"
            variant="ghost"
          >
            <span className="max-w-40 truncate">{roomTitle(snapshot, above, title)}</span>
          </Button>
        </span>
      ))}
      <span className="flex min-h-7 max-w-full min-w-0 items-center gap-0.5">
        <ChevronRight aria-hidden="true" className="size-3.5 shrink-0 text-faint" />
        <span
          aria-current="page"
          className="max-w-56 truncate pl-1.5 text-body font-medium text-fg"
        >
          {roomTitle(snapshot, room, title)}
        </span>
      </span>
    </nav>
  );
}
