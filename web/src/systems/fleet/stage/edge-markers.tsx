/**
 * Amber markers on the edge of the screen for sessions that wait for the owner outside it. The
 * camera moves them directly, without a render.
 */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/fleet_stage";
import { useLocale } from "@compozy/i18n/react";
import { ArrowRight } from "@compozy/ui/icons";
import { useEffect, useRef } from "react";

import type { Camera, Rect } from "./camera";
import { EDGE_SIDES, markerSpots, type EdgeSide, type MarkerSpot } from "./marker-spots";
import type { SceneSeat } from "./scene";

const NAME: Readonly<Record<EdgeSide, (locale: Locale) => string>> = {
  top: locale => m.fleet_stage_edge_top({}, { locale }),
  right: locale => m.fleet_stage_edge_right({}, { locale }),
  bottom: locale => m.fleet_stage_edge_bottom({}, { locale }),
  left: locale => m.fleet_stage_edge_left({}, { locale }),
};

/** Moves one marker. The camera calls this on each frame, so equal values write nothing. */
function placeMarker(node: HTMLElement, spot: MarkerSpot | undefined): void {
  if (node.hidden !== !spot) node.hidden = !spot;
  if (!spot) return;
  node.style.transform = `translate(${spot.x}px, ${spot.y}px) translate(-50%, -50%)`;
  node.style.setProperty("--fv-turn", `${spot.angle}rad`);
  const count = node.querySelector("[data-edge-count]");
  const words = String(spot.seats.length);
  if (count && count.textContent !== words) count.textContent = words;
}

export interface EdgeMarkersProps {
  camera: Camera;
  /** The seats of all sessions that need the owner. */
  asking: readonly SceneSeat[];
  /** The controls over the map, in screen pixels. */
  blocked: readonly Rect[];
  onGo: (seat: SceneSeat) => void;
}

export function EdgeMarkers({ camera, asking, blocked, onGo }: EdgeMarkersProps) {
  const locale = useLocale();
  const rootRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const root = rootRef.current;
    if (!root) return;
    const nodes = [...root.querySelectorAll<HTMLElement>("[data-edge]")];
    const place = () => {
      const spots = markerSpots(camera, asking, blocked);
      for (const node of nodes) {
        placeMarker(
          node,
          spots.find(({ side }) => side === node.dataset.edge)
        );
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
          aria-label={NAME[side](locale)}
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
