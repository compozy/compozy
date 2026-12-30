/** Where the owner goes on the map: a session, a computer, the next question or all of it. */
import { useState } from "react";

import type { FleetSnapshot } from "../contract";
import { needsYou } from "../lib/selectors";
import { insetFor } from "../map-insets";
import type { Camera, Rect } from "../stage/camera";
import type { Visit } from "../stage/hooks/use-stage-focus";
import type { Scene, SceneSeat } from "../stage/scene";

/** The zoom that shows one session with its name and its family around it. */
const VISIT_ZOOM = 1.1;

/** The step of the pill: the session, and its position when the owner went there. */
interface Asked {
  /** Null while the owner looks at the whole map. */
  id: string | null;
  index: number;
}

export interface MapVisitsInput {
  camera: Camera;
  scene: Scene;
  snapshot: FleetSnapshot;
  phone: boolean;
  /** The computer that a phone shows first, when the camera did not show one before. */
  startComputerId?: string | null;
  selectedId: string | null;
  onSelect: (sessionId: string | null) => void;
}

export interface MapVisits {
  /** The computer that a phone shows. */
  page: number;
  visited: Visit | null;
  asks: number;
  /** Position of the visited question, from 1. */
  position: number | null;
  goToSeat: (seat: SceneSeat) => void;
  goToPlace: (index: number) => void;
  goToNextAsk: () => void;
  goToAll: () => void;
}

export function useMapVisits({
  camera,
  scene,
  snapshot,
  phone,
  startComputerId = null,
  selectedId,
  onSelect,
}: MapVisitsInput): MapVisits {
  const [page, setPage] = useState(() => {
    const first = camera.page ?? startComputerId;
    return Math.max(
      0,
      scene.places.findIndex(({ plan }) => plan.computerId === first)
    );
  });
  const [asked, setAsked] = useState<Asked | null>(null);
  const [visited, setVisited] = useState<Visit | null>(null);
  const asks = needsYou(snapshot);
  const current = asks.findIndex(session => session.id === asked?.id);

  /** The camera keeps the computer too, because a room takes this map away and gives it back. */
  const turnTo = (index: number) => {
    setPage(index);
    camera.setPage(scene.places[index]?.plan.computerId ?? null);
  };

  const goToSeat = (seat: SceneSeat) => {
    camera.setUntouched(false);
    const { x, y } = seat.feet;
    camera.center({ x, y: y - seat.size / 2 }, Math.max(VISIT_ZOOM, camera.aim().zoom));
    setVisited({ seatId: seat.id });
    const step = asks.findIndex(session => session.id === seat.session.id);
    if (step >= 0) setAsked({ id: seat.session.id, index: step });
    const index = scene.places.findIndex(place => place.plan.computerId === seat.computerId);
    if (index >= 0) turnTo(index);
  };

  /** On a phone the label of each computer has its own height, so each one has its own insets. */
  const fit = (area: Rect) => {
    if (phone) insetFor({ camera, scene, snapshot, phone }, area);
    camera.fit(area);
  };

  const goToPlace = (index: number) => {
    const bounds = scene.places[index]?.bounds;
    if (!bounds) return;
    turnTo(index);
    camera.setUntouched(phone);
    fit(bounds);
  };

  const goToNextAsk = () => {
    // After an answer the next session has the position of the old one.
    const index = current >= 0 ? current + 1 : (asked?.index ?? 0);
    const next = asks[index % asks.length];
    const seat = next ? scene.seatOf.get(next.id) : null;
    if (!next || !seat) return;
    if (selectedId) onSelect(next.id);
    goToSeat(seat);
  };

  const goToAll = () => {
    camera.setUntouched(!phone);
    // The next step goes on from here.
    if (asked) setAsked({ id: null, index: current >= 0 ? current + 1 : asked.index });
    fit(camera.all());
  };

  return {
    page,
    visited,
    asks: asks.length,
    position: current >= 0 ? current + 1 : null,
    goToSeat,
    goToPlace,
    goToNextAsk,
    goToAll,
  };
}
