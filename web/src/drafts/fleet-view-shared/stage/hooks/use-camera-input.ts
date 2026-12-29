/** Drag, wheel, pinch and keys. Pointer math goes to the camera and never through React state. */
import { useEffect, type RefObject } from "react";

import type { Camera } from "../camera";

const DRAG_THRESHOLD = 4;
/** Zoom for one pixel of a pinch on a trackpad, and of a wheel with the zoom key. */
const PINCH_SPEED = 0.01;
const WHEEL_SPEED = 0.0022;
/** A mouse wheel sends large steps; a trackpad pinch sends small ones. */
const WHEEL_STEP = 40;
const LINE_HEIGHT = 16;

interface Touch {
  x: number;
  y: number;
}

const middle = (a: Touch, b: Touch) => ({ x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 });
const spread = (a: Touch, b: Touch) => Math.hypot(a.x - b.x, a.y - b.y);

export function useCameraInput(camera: Camera, stageRef: RefObject<HTMLElement | null>): void {
  useEffect(() => {
    const stage = stageRef.current;
    if (!stage) return;
    const pointers = new Map<number, Touch>();
    let start: Touch | null = null;
    let dragging = false;

    const local = (event: { clientX: number; clientY: number }): Touch => {
      const box = stage.getBoundingClientRect();
      return { x: event.clientX - box.left, y: event.clientY - box.top };
    };

    const onWheel = (event: WheelEvent) => {
      if ((event.target as Element).closest("[data-fv-chrome]")) return;
      event.preventDefault();
      const unit = event.deltaMode === WheelEvent.DOM_DELTA_LINE ? LINE_HEIGHT : 1;
      if (event.ctrlKey || event.metaKey) {
        const speed = Math.abs(event.deltaY) >= WHEEL_STEP ? WHEEL_SPEED : PINCH_SPEED;
        camera.zoomAt(local(event), Math.exp(-event.deltaY * unit * speed));
        return;
      }
      camera.pan(-event.deltaX * unit, -event.deltaY * unit);
    };

    const onDown = (event: PointerEvent) => {
      if (event.button !== 0 || (event.target as Element).closest("[data-fv-chrome]")) return;
      pointers.set(event.pointerId, local(event));
      start = local(event);
      dragging = false;
    };

    const onMove = (event: PointerEvent) => {
      const last = pointers.get(event.pointerId);
      if (!last) return;
      const next = local(event);
      if (!dragging && start && Math.hypot(next.x - start.x, next.y - start.y) > DRAG_THRESHOLD) {
        dragging = true;
        stage.setPointerCapture(event.pointerId);
        stage.setAttribute("data-fv-dragging", "");
      }
      if (!dragging) return;
      const other = [...pointers].find(([id]) => id !== event.pointerId)?.[1];
      if (other) {
        const from = middle(last, other);
        const to = middle(next, other);
        camera.zoomAt(to, spread(next, other) / Math.max(1, spread(last, other)));
        camera.pan(to.x - from.x, to.y - from.y);
      } else {
        camera.pan(next.x - last.x, next.y - last.y);
      }
      pointers.set(event.pointerId, next);
    };

    const onUp = (event: PointerEvent) => {
      pointers.delete(event.pointerId);
      if (pointers.size > 0) return;
      stage.removeAttribute("data-fv-dragging");
    };

    /** A drag that ends on a character must not click it. */
    const onClick = (event: MouseEvent) => {
      if (!dragging) return;
      dragging = false;
      event.stopPropagation();
      event.preventDefault();
    };

    stage.addEventListener("wheel", onWheel, { passive: false });
    stage.addEventListener("pointerdown", onDown);
    stage.addEventListener("pointermove", onMove);
    stage.addEventListener("pointerup", onUp);
    stage.addEventListener("pointercancel", onUp);
    stage.addEventListener("click", onClick, true);
    return () => {
      stage.removeEventListener("wheel", onWheel);
      stage.removeEventListener("pointerdown", onDown);
      stage.removeEventListener("pointermove", onMove);
      stage.removeEventListener("pointerup", onUp);
      stage.removeEventListener("pointercancel", onUp);
      stage.removeEventListener("click", onClick, true);
    };
  }, [camera, stageRef]);
}
