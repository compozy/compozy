/** The part of the screen around the map that the controls, the names and the cards need. */
import type { FleetSnapshot } from "./contract";
import type { Camera, Insets, Rect } from "./stage/camera";
import { questionRise } from "./stage/labels";
import { topRoom } from "./stage/place-label-plan";
import { nextDetail } from "./stage/readout";
import type { Scene } from "./stage/scene";

/** The controls at the top and the bottom keep this much of the map free. */
const INSETS: Insets = { top: 60, right: 28, bottom: 28, left: 28 };
const PHONE_INSETS: Insets = { top: 60, right: 8, bottom: 76, left: 8 };
/** No question has a card below this zoom. */
const CARD_ZOOM = 0.4;
/** Free pixels between the pill and the fitted map. */
const CARD_ROOM = 14;
/** The pill in the top left corner. No name of a computer stands on it. */
const CORNER = { width: 150, height: 50 };
/** The bar of a map without sessions. */
const EMPTY_ROOM = 52;

export interface MapInsetsInput {
  camera: Camera;
  scene: Scene;
  snapshot: FleetSnapshot;
  phone: boolean;
}

/** Gives the camera the insets that fit `area` and keep the first cards below the controls. */
export function insetFor({ camera, scene, snapshot, phone }: MapInsetsInput, area: Rect): void {
  const room = snapshot.sessions.length === 0 ? EMPTY_ROOM : 0;
  const plain = phone ? PHONE_INSETS : INSETS;
  const base = { ...plain, top: plain.top + room };
  camera.setInsets(base);
  const pose = camera.fitPose(area);
  const { zoom } = pose;
  const detail = nextDetail(null, zoom);
  const { width } = camera.viewport;
  const labels = topRoom({ scene, snapshot, area, pose, detail, width, corner: CORNER });
  const top = Math.max(base.top, labels + room);
  if (zoom < CARD_ZOOM) {
    camera.setInsets({ ...base, top });
    return;
  }
  const seats = scene.places.flatMap(place => place.seats);
  const inside = seats.filter(({ feet }) => feet.y >= area.y && feet.y <= area.y + area.height);
  const rise = questionRise(inside, area, zoom) - CARD_ROOM;
  camera.setInsets({ ...base, top: Math.max(top, base.top + rise) });
}
