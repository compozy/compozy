/** The map with its camera, its layout and the controls over it. */
import { X } from "@compozy/ui/icons";
import { useRef, useState } from "react";

import { Button } from "@compozy/ui";

import { AttentionPill } from "./chrome/attention-pill";
import { ComputerPager } from "./chrome/computer-pager";
import { FleetEmpty, FleetLoading } from "./chrome/fleet-notice";
import { MiniMap } from "./chrome/mini-map";
import { ZoomControls } from "./chrome/zoom-controls";
import type { FleetSnapshot } from "./contract";
import { useFleetScene } from "./hooks/use-fleet-scene";
import { useMapCamera } from "./hooks/use-map-camera";
import { useMapVisits } from "./hooks/use-map-visits";
import { useSize, type Size } from "./hooks/use-size";
import { Camera } from "./stage/camera";
import { FleetStage } from "./stage/fleet-stage";
import type { StagedPlaceStyle } from "./stage/stage-options";

export interface FleetMapProps {
  snapshot: FleetSnapshot;
  style: StagedPlaceStyle;
  /** Shows one computer at a time and lets the owner step through them. */
  phone: boolean;
  selectedId: string | null;
  litRootId: string | null;
  onSelect: (sessionId: string | null) => void;
  onAnswer: (sessionId: string, allowed: boolean) => void;
  onReconnect: (computerId: string) => void;
  onNewSession: () => void;
}

export function FleetMap(props: FleetMapProps) {
  const ref = useRef<HTMLDivElement>(null);
  const size = useSize(ref);
  return (
    <div className="relative min-h-0 min-w-0 flex-1 overflow-hidden" ref={ref}>
      {size ? <SizedMap {...props} size={size} /> : null}
    </div>
  );
}

function SizedMap({
  snapshot,
  style,
  phone,
  selectedId,
  litRootId,
  onSelect,
  onAnswer,
  onReconnect,
  onNewSession,
  size,
}: FleetMapProps & { size: Size }) {
  const [camera] = useState(() => new Camera());
  const { scene, worldKey, hasOpenGroups, openGroup, closeGroups } = useFleetScene(
    snapshot,
    style,
    size
  );
  const visits = useMapVisits({ camera, scene, snapshot, phone, selectedId, onSelect });
  const { page } = visits;
  useMapCamera({ camera, scene, worldKey, snapshot, size, phone, page, selectedId });

  return (
    <FleetStage
      camera={camera}
      litRootId={litRootId}
      onAnswer={onAnswer}
      onComputerAction={onReconnect}
      onGoToSeat={visits.goToSeat}
      onOpenPlace={id =>
        visits.goToPlace(scene.places.findIndex(place => place.plan.computerId === id))
      }
      onSelect={onSelect}
      onToggleGroup={groupId => {
        camera.setUntouched(false);
        openGroup(groupId);
      }}
      scene={scene}
      selectedId={selectedId}
      snapshot={snapshot}
      style={style}
      visit={visits.visited}
      waiting={<FleetLoading />}
    >
      <div className="absolute top-3 left-3 flex items-center gap-2">
        <AttentionPill count={visits.asks} onNext={visits.goToNextAsk} position={visits.position} />
        {hasOpenGroups ? (
          <Button
            className="shadow-overlay"
            data-fv-chrome=""
            onClick={closeGroups}
            size="sm"
            type="button"
            variant="secondary"
          >
            <X aria-hidden="true" data-icon="inline-start" />
            Close groups
          </Button>
        ) : null}
      </div>
      {snapshot.sessions.length === 0 ? <FleetEmpty onNew={onNewSession} /> : null}
      <div className="absolute right-3 bottom-3 flex flex-col items-end gap-2">
        {phone ? null : <MiniMap camera={camera} scene={scene} snapshot={snapshot} />}
        <ZoomControls camera={camera} fitOnly={phone} onFitAll={visits.goToAll} />
      </div>
      {phone ? (
        <div className="absolute bottom-3 left-3">
          <ComputerPager index={visits.page} onChange={visits.goToPlace} snapshot={snapshot} />
        </div>
      ) : null}
    </FleetStage>
  );
}
