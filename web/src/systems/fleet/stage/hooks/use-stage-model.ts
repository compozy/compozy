/**
 * What the stage shows now: the part of the world in the view, the names that have a place, and the
 * characters with the pointer, the focus and the tab stop.
 */
import type { ReactNode } from "react";

import type { FleetSnapshot } from "../../contract";
import type { Camera } from "../camera";
import { windowReach } from "../cull";
import { familyStops } from "../keyboard";
import { focusLabels } from "../labels";
import { isCurrent } from "../readout";
import type { Scene, SceneSeat } from "../scene";
import { useArtReady } from "./use-art-ready";
import { useLabelPlan } from "./use-label-plan";
import { useShownPlaces } from "./use-shown-places";
import { useStageFocus, type Visit } from "./use-stage-focus";
import { useStageMotion } from "./use-stage-motion";
import { useStageView } from "./use-stage-view";

/** With more characters than this on the screen, only the ones that need the owner move. */
const LIVE_CHARACTERS = 70;

export interface StageModelInput {
  /** The owner can see the window of the map. */
  visible: boolean;
  scene: Scene;
  snapshot: FleetSnapshot;
  camera: Camera;
  styleId: string;
  selectedId: string | null;
  visit: Visit | null;
  /** The controls over the map. The names leave their place free. */
  controls: ReactNode;
}

export function useStageModel({
  scene,
  snapshot,
  camera,
  styleId,
  selectedId,
  visit,
  controls,
  visible,
}: StageModelInput) {
  const { awake, calm } = useStageMotion(visible);
  const { stageRef, layerRef, readout, hovered, rest } = useStageView({
    camera,
    controls,
    reach: windowReach(scene),
    still: calm,
  });
  const focus = useStageFocus(stageRef, camera, visit);
  const { focusId, heldId, lastId, closedId } = focus;

  const { detail, zoom, window } = readout;
  const selectedSeatId = selectedId ? (scene.seatOf.get(selectedId)?.id ?? null) : null;
  const labels = useLabelPlan({
    scene,
    snapshot,
    camera,
    zoom,
    detail,
    rest,
    // The plan of a view at rest stays while the owner drags the map.
    window: rest ? null : window,
    selectedId: selectedSeatId,
  });
  const focusSeat = focusId ? (scene.byId.get(focusId) ?? null) : null;
  const hoveredSeat = hovered.seatId ? (scene.byId.get(hovered.seatId) ?? null) : null;
  const over = hoveredSeat ?? focusSeat;
  const canOpen = hoveredSeat !== null || closedId === null || closedId !== focusId;
  const focused = focusLabels(labels, over, detail, canOpen);

  const kept = new Set([focusId, heldId].flatMap(id => id ?? []));
  const shown = useShownPlaces(scene, window, kept);
  const seats = shown.flatMap(item => item.seats);
  const artReady = useArtReady(stageRef, styleId, rest !== null && isCurrent(readout, rest));
  return {
    stageRef,
    layerRef,
    focus,
    awake,
    calm,
    detail,
    zoom,
    rest,
    labels,
    focused,
    over,
    hasOpenedCard: over === focusSeat && focused.card !== null,
    hoveredComputerId: hovered.computerId,
    selectedSeatId,
    shown,
    seats,
    artReady,
    still: calm || seats.length > LIVE_CHARACTERS || detail === "far",
    tabStopId: tabStopOf(scene, seats, [focusId, heldId, lastId]),
  };
}

/** Tab comes back to the last character. When it is not drawn, Tab goes to the first family here. */
function tabStopOf(
  scene: Scene,
  seats: readonly SceneSeat[],
  recent: readonly (string | null)[]
): string | null {
  const drawn = new Set(seats.map(({ id }) => id));
  return (
    recent.find(id => id !== null && drawn.has(id)) ??
    familyStops(scene).find(([lead]) => lead && drawn.has(lead.id))?.[0]?.id ??
    seats[0]?.id ??
    null
  );
}
