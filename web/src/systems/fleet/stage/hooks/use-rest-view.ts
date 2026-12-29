/**
 * What the screen shows while the camera stands still: the exact pose and the controls over the
 * map. Words use it to stay inside the view. During a zoom there is no rest view.
 */
import { useEffect, useState, type RefObject } from "react";

import type { Camera, Rect } from "../camera";

export interface RestView {
  zoom: number;
  /** The view in screen pixels, with the world origin as zero. */
  view: Rect;
  /** The controls in screen pixels, with the corner of the map as zero. */
  controls: readonly Rect[];
}

const CONTROLS = ":scope > :not(.fv-world) [data-fv-chrome]:not([data-edge])";

function controlRects(stage: HTMLElement): readonly Rect[] {
  const box = stage.getBoundingClientRect();
  return [...stage.querySelectorAll<HTMLElement>(CONTROLS)].flatMap((node): Rect[] => {
    const { left, top, width, height } = node.getBoundingClientRect();
    return width === 0 ? [] : [{ x: left - box.left, y: top - box.top, width, height }];
  });
}

const sameRect = (a: Rect, b: Rect) =>
  a.x === b.x && a.y === b.y && a.width === b.width && a.height === b.height;

function same(a: RestView | null, b: RestView): boolean {
  return (
    a !== null &&
    a.zoom === b.zoom &&
    sameRect(a.view, b.view) &&
    a.controls.length === b.controls.length &&
    a.controls.every((rect, index) => sameRect(rect, b.controls[index]!))
  );
}

/** `watched` changes when a control can appear or go. */
export function useRestView(
  camera: Camera,
  stageRef: RefObject<HTMLElement | null>,
  watched: unknown
): RestView | null {
  const [rest, setRest] = useState<RestView | null>(null);
  useEffect(() => {
    let shown: RestView | null = null;
    const show = (next: RestView | null) => {
      if (next === shown || (next && same(shown, next))) return;
      shown = next;
      setRest(now => (next && same(now, next) ? now : next));
    };
    const read = () => {
      const stage = stageRef.current;
      if (!stage || camera.viewport.width === 0) return;
      const { x, y, zoom } = camera.pose;
      show({
        zoom,
        view: { x: -x, y: -y, ...camera.viewport },
        controls: controlRects(stage),
      });
    };
    read();
    const stopRest = camera.onRest(read);
    // A zoom makes the last rest view false. A pan only moves away from it.
    const stopMove = camera.subscribe(() => {
      if (shown && shown.zoom !== camera.pose.zoom) show(null);
    });
    return () => {
      stopRest();
      stopMove();
    };
  }, [camera, stageRef, watched]);
  return rest;
}
