/**
 * Amber markers on the edge of the screen for sessions that wait for the owner outside it. The
 * camera moves them directly, without a render.
 */
import { ArrowRight } from "@compozy/ui/icons";
import { useEffect, useRef } from "react";

import type { Camera, Rect } from "./camera";
import { EDGE_SIDES, markerSpots, type EdgeSide } from "./marker-spots";
import type { SceneSeat } from "./scene";

const WHERE: Readonly<Record<EdgeSide, string>> = {
  top: "above",
  right: "to the right",
  bottom: "below",
  left: "to the left",
};

export interface EdgeMarkersProps {
  camera: Camera;
  /** The seats of all sessions that need the owner. */
  asking: readonly SceneSeat[];
  /** The controls over the map, in screen pixels. */
  blocked: readonly Rect[];
  onGo: (seat: SceneSeat) => void;
}

export function EdgeMarkers({ camera, asking, blocked, onGo }: EdgeMarkersProps) {
  const rootRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const root = rootRef.current;
    if (!root) return;
    const nodes = [...root.querySelectorAll<HTMLElement>("[data-edge]")];
    const place = () => {
      const spots = markerSpots(camera, asking, blocked);
      for (const node of nodes) {
        const spot = spots.find(({ side }) => side === node.dataset.edge);
        node.hidden = !spot;
        if (!spot) continue;
        node.style.transform = `translate(${spot.x}px, ${spot.y}px) translate(-50%, -50%)`;
        node.style.setProperty("--fv-turn", `${spot.angle}rad`);
        node.querySelector("[data-edge-count]")!.textContent = String(spot.seats.length);
      }
    };
    place();
    return camera.subscribe(place);
  }, [camera, asking, blocked]);

  const goTo = (side: EdgeSide) => {
    const spot = markerSpots(camera, asking, blocked).find(item => item.side === side);
    if (spot) onGo(spot.seats[0]!);
  };

  return (
    <div className="contents" ref={rootRef}>
      {EDGE_SIDES.map(side => (
        <button
          aria-label={`Go to the session that needs you ${WHERE[side]}`}
          className="fv-edge"
          data-edge={side}
          data-fv-chrome=""
          hidden
          key={side}
          onClick={() => goTo(side)}
          type="button"
        >
          <span data-edge-count="" />
          <ArrowRight aria-hidden="true" className="fv-edge-arrow size-3.5" />
        </button>
      ))}
    </div>
  );
}
