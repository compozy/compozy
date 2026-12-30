/** The scene, the camera and the steps of the owner: a seat, a computer, the next question, all. */
import { useEffect, useEffectEvent } from "react";

import { usePhone } from "../chrome/hooks/use-phone";
import type { FleetSnapshot } from "../contract";
import type { Camera } from "../stage/camera";
import type { SceneSeat } from "../stage/scene";
import type { StagedPlaceStyle } from "../stage/stage-options";
import { useFleetScene } from "./use-fleet-scene";
import { useMapCamera } from "./use-map-camera";
import { useMapVisits } from "./use-map-visits";
import type { Size } from "./use-size";

export interface MapControlInput {
  snapshot: FleetSnapshot;
  style: StagedPlaceStyle;
  size: Size;
  camera: Camera;
  focusedComputerId: string | null;
  onFocusComputer?: (computerId: string | null) => void;
  selectedSessionId: string | null;
  onOpenSession: (sessionId: string | null) => void;
}

export function useMapControl({
  snapshot,
  style,
  size,
  camera,
  focusedComputerId,
  onFocusComputer,
  selectedSessionId,
  onOpenSession,
}: MapControlInput) {
  const phone = usePhone();
  const { scene, worldKey, hasOpenGroups, openGroup, closeGroups } = useFleetScene(
    snapshot,
    style,
    size
  );
  const placeOf = (computerId: string | null) =>
    scene.places.findIndex(({ plan }) => plan.computerId === computerId);
  const visits = useMapVisits({
    camera,
    scene,
    snapshot,
    phone,
    startPage: Math.max(0, placeOf(focusedComputerId)),
    selectedId: selectedSessionId,
    onSelect: onOpenSession,
  });
  useMapCamera({
    camera,
    scene,
    worldKey,
    snapshot,
    size,
    phone,
    page: visits.page,
    selectedId: selectedSessionId,
  });

  // Another style is another world. The camera shows the same computer in it.
  const showFocused = useEffectEvent(() => {
    if (!camera.enterPlace(focusedComputerId, worldKey)) return;
    const index = placeOf(focusedComputerId);
    if (index >= 0) visits.goToPlace(index);
  });
  useEffect(() => {
    showFocused();
  }, [focusedComputerId, worldKey]);

  const goToPlace = (index: number) => {
    visits.goToPlace(index);
    onFocusComputer?.(scene.places[index]?.plan.computerId ?? null);
  };
  /** A session is a closer look than a computer, so no computer fills the map after it. */
  const leavePlace = () => onFocusComputer?.(null);

  return {
    scene,
    phone,
    visits,
    hasOpenGroups,
    closeGroups,
    openGroup: (groupId: string) => {
      camera.setUntouched(false);
      openGroup(groupId);
    },
    goToPlace,
    goToComputer: (computerId: string) => goToPlace(placeOf(computerId)),
    goToSeat: (seat: SceneSeat) => {
      visits.goToSeat(seat);
      leavePlace();
    },
    goToNextAsk: () => {
      visits.goToNextAsk();
      leavePlace();
    },
    goToAll: () => {
      visits.goToAll();
      leavePlace();
    },
  };
}
