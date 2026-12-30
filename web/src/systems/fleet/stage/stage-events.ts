/** What a key and a click on the map do. */
import type { KeyboardEvent, MouseEvent } from "react";

import { ownerIdOf, seatId } from "../layout/ids";
import type { Camera } from "./camera";
import { directionOf, familyAfter, neighborOf } from "./keyboard";
import type { Scene, SceneSeat } from "./scene";

const KEY_ZOOM = 1.3;
const KEY_PAN = 90;

export interface StageKeyActions {
  scene: Scene;
  camera: Camera;
  /** The focus opened a card that Escape can close. */
  hasOpenedCard: boolean;
  closeCard: () => void;
  focusOn: (seat: SceneSeat) => void;
  /** Gives the focus back to the map. */
  leave: () => void;
  /** What Escape does when nothing is open: it closes the session, or it leaves the room. */
  onLeave: () => void;
}

/** The buttons of a question card, in their order. */
const stopsIn = (card: Element | null): readonly HTMLElement[] =>
  card ? [...card.querySelectorAll<HTMLElement>("button:not(:disabled)")] : [];

const cardOf = (stage: Element, id: string) =>
  stage.querySelector(`.fv-bubble[data-seat=${JSON.stringify(id)}]`);

/** The keyboard goes from a character into its card, and from the card to the next family. */
function handleCardKey(
  event: KeyboardEvent<HTMLElement>,
  card: HTMLElement,
  { scene, focusOn }: StageKeyActions
): void {
  const seat = scene.byId.get(card.dataset.seat ?? "");
  if (!seat) return;
  if (event.key === "Escape") focusOn(seat);
  else if (event.key === "Tab") {
    const stops = stopsIn(card);
    if (event.target !== (event.shiftKey ? stops[0] : stops[stops.length - 1])) return;
    const next = event.shiftKey ? seat : familyAfter(scene, seat, 1);
    if (!next) return;
    focusOn(next);
  } else return;
  event.preventDefault();
}

/** Escape closes the card first, then it leaves the character, and then `onLeave` has it. */
function handleEscape(
  current: SceneSeat | undefined,
  { hasOpenedCard, closeCard, leave, onLeave }: StageKeyActions
): void {
  if (current && hasOpenedCard) closeCard();
  else if (current) leave();
  else onLeave();
}

export function handleStageKey(event: KeyboardEvent<HTMLElement>, actions: StageKeyActions): void {
  const { scene, camera, focusOn } = actions;
  const target = event.target as HTMLElement;
  const card = target.closest<HTMLElement>(".fv-bubble");
  if (card) {
    handleCardKey(event, card, actions);
    return;
  }
  // A key with a modifier belongs to the browser or the app.
  if (target.closest("[data-fv-chrome]") || event.metaKey || event.ctrlKey || event.altKey) return;
  const direction = directionOf(event.key);
  const current = scene.byId.get(target.dataset.seat ?? "");
  if (event.key === "+" || event.key === "=") camera.zoomStep(KEY_ZOOM);
  else if (event.key === "-") camera.zoomStep(1 / KEY_ZOOM);
  else if (event.key === "0") camera.fit();
  else if (event.key === "Escape") handleEscape(current, actions);
  else if (event.key === "Tab" && current) {
    const answer = event.shiftKey ? null : stopsIn(cardOf(event.currentTarget, current.id))[0];
    const next = familyAfter(scene, current, event.shiftKey ? -1 : 1);
    if (answer) answer.focus({ preventScroll: true });
    else if (next) focusOn(next);
    else return;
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
  focusSeat: (seatId: string) => void;
  onSelect: (sessionId: string | null) => void;
  onToggleGroup: (groupId: string) => void;
  onOpenPlace: (computerId: string) => void;
}

export function handleStageClick(
  event: MouseEvent<HTMLElement>,
  { scene, focusSeat, onSelect, onToggleGroup, onOpenPlace }: StageClickActions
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
  else if (seat.seat.kind === "group") {
    onToggleGroup(seat.id);
    // A key opened the group. Its button goes away, so the first session of it gets the focus.
    if (event.detail === 0) focusSeat(seatId(ownerIdOf(seat.session)));
  } else onSelect(seat.session.id);
}
