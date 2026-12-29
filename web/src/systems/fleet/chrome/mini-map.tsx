/**
 * The whole world in small. It shows only while a part of the world is outside the screen. A press
 * or a drag moves the camera. Keys and the place names do the same without a pointer.
 */
import { useEffect, useRef, type PointerEvent } from "react";

import { cn } from "@compozy/ui";

import { lightOf } from "../characters/light";
import { ComputerIcon } from "../computers/computer-icon";
import type { FleetSnapshot } from "../contract";
import { computerById } from "../lib/selectors";
import type { Camera } from "../stage/camera";
import type { Scene } from "../stage/scene";
import { PLATE } from "./plate";

const BOX = { width: 172, height: 112 };
/** World pixels that can leave the screen before the map appears. */
const SLACK = 24;
const DOT = 1.6;
const ASK_DOT = 3.2;
/** An always-on agent. */
const HOME_DOT = 2;
/** The machine at the top of its place. A narrower place has no room for it. */
const ICON = { size: 18, place: 26 };

export interface MiniMapProps {
  camera: Camera;
  scene: Scene;
  snapshot: FleetSnapshot;
}

export function MiniMap({ camera, scene, snapshot }: MiniMapProps) {
  const rootRef = useRef<HTMLDivElement>(null);
  const viewRef = useRef<SVGRectElement>(null);
  const { width, height } = scene.world;
  const scale = Math.min(BOX.width / Math.max(1, width), BOX.height / Math.max(1, height));
  const size = { width: width * scale, height: height * scale };

  useEffect(() => {
    const place = () => {
      const view = camera.view();
      const { insets, pose } = camera;
      const seen = {
        x: view.x + insets.left / pose.zoom,
        y: view.y,
        right: view.x + view.width - insets.right / pose.zoom,
        bottom: view.y + view.height,
      };
      const all =
        seen.x <= SLACK &&
        seen.y <= SLACK &&
        seen.right >= width - SLACK &&
        seen.bottom >= height - SLACK;
      if (rootRef.current) rootRef.current.hidden = all;
      const rect = viewRef.current;
      if (!rect) return;
      const left = Math.max(0, seen.x * scale);
      const top = Math.max(0, seen.y * scale);
      rect.setAttribute("x", String(left));
      rect.setAttribute("y", String(top));
      rect.setAttribute(
        "width",
        String(Math.max(4, Math.min(size.width, seen.right * scale) - left))
      );
      rect.setAttribute(
        "height",
        String(Math.max(4, Math.min(size.height, seen.bottom * scale) - top))
      );
    };
    place();
    return camera.subscribe(place);
  }, [camera, width, height, scale, size.width, size.height]);

  const moveTo = (event: PointerEvent<SVGSVGElement>) => {
    const box = event.currentTarget.getBoundingClientRect();
    camera.setUntouched(false);
    camera.center(
      { x: (event.clientX - box.left) / scale, y: (event.clientY - box.top) / scale },
      camera.pose.zoom,
      { jump: event.type === "pointermove" }
    );
  };

  return (
    <div
      aria-hidden="true"
      className={cn(PLATE, "p-1.5")}
      data-fv-chrome=""
      data-testid="fleet-mini-map"
      hidden
      ref={rootRef}
    >
      <div className="relative">
        <svg
          className="block cursor-pointer touch-none"
          height={size.height}
          onPointerDown={event => {
            event.currentTarget.setPointerCapture(event.pointerId);
            moveTo(event);
          }}
          onPointerMove={event => {
            if (event.currentTarget.hasPointerCapture(event.pointerId)) moveTo(event);
          }}
          width={size.width}
        >
          {scene.places.map(({ plan, bounds, seats }) => {
            const online = computerById(snapshot, plan.computerId)?.link === "online";
            return (
              <g key={plan.computerId} opacity={online ? 1 : 0.5}>
                <rect
                  className="fill-surface-2"
                  height={bounds.height * scale}
                  rx={3}
                  width={bounds.width * scale}
                  x={bounds.x * scale}
                  y={bounds.y * scale}
                />
                {seats.map(({ id, feet, session, agent, online }) =>
                  session.state === "needs_you" ? null : (
                    <circle
                      className={
                        agent && lightOf(session, online) !== "off" ? "fv-lamp-dot" : "fill-subtle"
                      }
                      cx={feet.x * scale}
                      cy={feet.y * scale}
                      key={id}
                      r={agent ? HOME_DOT : DOT}
                    />
                  )
                )}
                {seats.map(({ id, feet, session }) =>
                  session.state === "needs_you" ? (
                    <circle
                      className="fill-attn"
                      cx={feet.x * scale}
                      cy={feet.y * scale}
                      key={id}
                      r={ASK_DOT}
                    />
                  ) : null
                )}
              </g>
            );
          })}
          <rect className="fill-none stroke-fg-2" ref={viewRef} rx={3} strokeWidth={1.5} />
        </svg>
        {scene.places.map(({ plan, bounds }) => {
          const computer = computerById(snapshot, plan.computerId);
          if (!computer || bounds.width * scale < ICON.place) return null;
          return (
            <ComputerIcon
              className="pointer-events-none absolute"
              device={computer.device}
              dim={computer.link !== "online"}
              key={plan.computerId}
              size={ICON.size}
              style={{
                left: (bounds.x + bounds.width / 2) * scale - ICON.size / 2,
                top: Math.max(0, bounds.y * scale - ICON.size / 3),
              }}
            />
          );
        })}
      </div>
    </div>
  );
}
