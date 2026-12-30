/** The Sessions window in Map mode, with the session panel beside the map. */
import { Plus } from "@compozy/ui/icons";
import { useState } from "react";

import { Button } from "@compozy/ui";

import { StylePicker } from "@/systems/fleet/chrome/style-picker";
import type { FleetSnapshot, PlaceStyleId } from "@/systems/fleet/contract";
import { FleetMap } from "@/systems/fleet/fleet-map";
import { usePlaceStyle } from "@/systems/fleet/hooks/use-place-style";
import type { MapRoom } from "@/systems/fleet/lib/rooms";
import { needsYou, sessionById } from "@/systems/fleet/lib/selectors";
import { SessionViewToggle } from "@/systems/session/components/session-board/session-view-toggle";

import { DraftShell } from "../always-on-agents-shared/draft-shell";
import { useMediaQuery } from "../always-on-agents-shared/hooks/use-media-query";
import { useMapView } from "./hooks/use-map-view";
import { SessionPanel } from "./session-panel";

const NARROW = "(max-width: 879.98px)";
const ignore = () => undefined;

export interface MapScenario {
  snapshot: FleetSnapshot;
  styleId?: PlaceStyleId;
  room?: MapRoom;
  sessionId?: string;
}

export function MapWindow({ scenario }: { scenario: MapScenario }) {
  const { snapshot } = scenario;
  const narrow = useMediaQuery(NARROW);
  const [styleId, setStyleId] = useState<PlaceStyleId>(scenario.styleId ?? "offices");
  const { room, setRoom, sessionId, setSessionId, computerId, setComputerId } =
    useMapView(scenario);
  const { style } = usePlaceStyle(styleId);
  const open = sessionId ? sessionById(snapshot, sessionId) : null;
  return (
    <DraftShell
      app="sessions"
      sessionBadge={needsYou(snapshot).length}
      title="Sessions"
      topbar={{
        start: <SessionViewToggle iconsOnly={narrow} onValueChange={ignore} value="map" />,
        crumb: "Sessions",
        actions: (
          <>
            <StylePicker iconOnly={narrow} onChange={setStyleId} value={styleId} />
            <Button
              aria-label="New session"
              size={narrow ? "icon-sm" : "sm"}
              type="button"
              variant="secondary"
            >
              <Plus aria-hidden="true" data-icon="inline-start" />
              {narrow ? null : "New session"}
            </Button>
          </>
        ),
      }}
    >
      <div className="relative flex min-h-0 min-w-0 flex-1 overflow-hidden">
        {style ? (
          <FleetMap
            focusedComputerId={computerId}
            onAnswer={() => Promise.resolve({ outcome: "answered" })}
            onFocusComputer={setComputerId}
            onNewSession={ignore}
            onOpenRoom={setRoom}
            onOpenSession={setSessionId}
            onRetry={ignore}
            onRetryComputer={ignore}
            room={room}
            selectedSessionId={sessionId}
            snapshot={snapshot}
            style={style}
            visible
          />
        ) : null}
        {open ? (
          <SessionPanel
            key={open.id}
            narrow={narrow}
            onClose={() => setSessionId(null)}
            session={open}
          />
        ) : null}
      </div>
    </DraftShell>
  );
}
