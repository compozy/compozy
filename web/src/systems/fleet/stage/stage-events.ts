/** What a key and a click on the map do. */
import type { KeyboardEvent, MouseEvent } from "react";

import type { Camera } from "./camera";
import { directionOf, familyAfter, neighborOf } from "./keyboard";
import type { Scene, SceneSeat } from "./scene";

const KEY_ZOOM = 1.3;
const KEY_PAN = 90;

export interface StageKeyActions {
  scene: Scene;
  camera: Camera;
  focusOn: (seat: SceneSeat) => void;
  onSelect: (sessionId: string | null) => void;
}

export function handleStageKey(
  event: KeyboardEvent<HTMLElement>,
  { scene, camera, focusOn, onSelect }: StageKeyActions
): void {
  const target = event.target as HTMLElement;
  if (target.closest("[data-fv-chrome]")) return;
  const direction = directionOf(event.key);
  const current = scene.byId.get(target.dataset.seat ?? "");
  if (event.key === "+" || event.key === "=") camera.zoomStep(KEY_ZOOM);
  else if (event.key === "-") camera.zoomStep(1 / KEY_ZOOM);
  else if (event.key === "0") camera.fit();
  else if (event.key === "Escape") onSelect(null);
  else if (event.key === "Tab" && current) {
    const next = familyAfter(scene, current, event.shiftKey ? -1 : 1);
    if (!next) return;
    focusOn(next);
  } else if (direction && current) {
    const next = neighborOf(scene, current, direction);
    if (next) focusOn(next);
  } else if (direction) {
    const step = { up: [0, 1], down: [0, -1], left: [1, 0], right: [-1, 0] }[direction];
    camera.pan(step[0]! * KEY_PAN, step[1]! * KEY_PAN);
  } else return;
  event.preventDefault();
}

export interface StageClickActions {
  scene: Scene;
  onSelect: (sessionId: string | null) => void;
  onToggleGroup: (groupId: string) => void;
  onOpenPlace: (computerId: string) => void;
}

export function handleStageClick(
  event: MouseEvent<HTMLElement>,
  { scene, onSelect, onToggleGroup, onOpenPlace }: StageClickActions
): void {
  const target = event.target as Element;
  if (target.closest("[data-fv-chrome]")) return;
  const atRest = target.closest<HTMLElement>("[data-rest]")?.dataset.rest;
  if (atRest) {
    onOpenPlace(atRest);
    return;
  }
  const seat = scene.byId.get(target.closest<HTMLElement>("[data-seat]")?.dataset.seat ?? "");
  if (!seat) onSelect(null);
  else if (seat.seat.kind === "group") onToggleGroup(seat.id);
  else onSelect(seat.session.id);
}
