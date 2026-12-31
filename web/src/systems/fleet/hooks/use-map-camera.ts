/** Tells the camera the size of the view, the world and what to show. The camera is outside React. */
import { useEffect, useEffectEvent, useLayoutEffect } from "react";

import type { FleetSnapshot } from "../contract";
import { insetFor } from "../map-insets";
import type { Camera } from "../stage/camera";
import type { Scene, SceneSeat } from "../stage/scene";
import type { Size } from "./use-size";

/** A session nearer to a side of the view than this moves the camera when the owner selects it. */
const VISIT_MARGIN = 90;

export interface MapCameraInput {
  camera: Camera;
  scene: Scene;
  worldKey: string;
  snapshot: FleetSnapshot;
  size: Size;
  phone: boolean;
  /** The computer that a phone shows. */
  page: number;
  selectedId: string | null;
}

function keepInView(camera: Camera, seat: SceneSeat, size: Size): void {
  const at = camera.toScreen(seat.feet, camera.aim());
  const seen =
    at.x > VISIT_MARGIN &&
    at.x < size.width - VISIT_MARGIN &&
    at.y > VISIT_MARGIN &&
    at.y < size.height - VISIT_MARGIN;
  if (!seen) camera.center(seat.feet);
}

export function useMapCamera({
  camera,
  scene,
  worldKey,
  snapshot,
  size,
  phone,
  page,
  selectedId,
}: MapCameraInput): void {
  const show = useEffectEvent(() => {
    const input = { camera, scene, snapshot, phone };
    insetFor(input, camera.all());
    camera.setViewport(size.width, size.height);
    const { world, places } = scene;
    const left = places.length > 0 ? Math.min(...places.map(({ bounds }) => bounds.x)) : 0;
    camera.setWorld(world.width, world.height, left);
    // Another style or another shape is another world, so a flight to it has no meaning.
    const jump = camera.enterWorld(worldKey);
    if (jump) camera.setUntouched(true);
    if (camera.untouched) {
      const area = (phone ? scene.places[page]?.bounds : null) ?? camera.all();
      insetFor(input, area);
      camera.fit(area, { jump });
    }
    const seat = selectedId ? scene.seatOf.get(selectedId) : null;
    if (seat && !camera.untouched) keepInView(camera, seat, size);
  });

  // The page is not in the list: `goToPlace` has its own flight.
  useLayoutEffect(() => {
    show();
  }, [camera, scene, size.width, size.height, phone, selectedId, worldKey]);

  useEffect(() => () => camera.land(), [camera]);
}
