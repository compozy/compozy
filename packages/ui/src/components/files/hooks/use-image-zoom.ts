"use client";

import * as React from "react";

/** `fit` scales a large image down to the viewport; a number is CSS pixels per image pixel. */
export type ImageZoom = "fit" | number;

const MIN_ZOOM = 0.05;
const MAX_ZOOM = 16;
const ZOOM_STEPS = [0.05, 0.1, 0.25, 0.5, 0.75, 1, 1.5, 2, 3, 4, 6, 8, 12, 16];
// A step must differ visibly from the current scale, so 99.6 % steps past 100 %.
const STEP_TOLERANCE = 0.01;
// Wheel and pinch zoom follow the pixel delta, capped so one mouse notch stays near one step.
const WHEEL_ZOOM_RATE = 0.01;
const WHEEL_DELTA_LIMIT = 25;
const WHEEL_LINE_HEIGHT = 16;

/** The image point (as fractions of its box) that must stay under a viewport position. */
interface ZoomAnchor {
  x: number;
  y: number;
  clientX: number;
  clientY: number;
}

function steppedZoom(zoom: number, direction: 1 | -1): number {
  const next =
    direction === 1
      ? ZOOM_STEPS.find(step => step > zoom * (1 + STEP_TOLERANCE))
      : ZOOM_STEPS.filter(step => step < zoom * (1 - STEP_TOLERANCE)).at(-1);
  return next ?? zoom;
}

function wheeledZoom(zoom: number, delta: number): number {
  const next = zoom * Math.exp(-delta * WHEEL_ZOOM_RATE);
  // A fitted image can be smaller than the least zoom, and zoom out must never enlarge it.
  return Math.min(MAX_ZOOM, Math.max(Math.min(MIN_ZOOM, zoom), next));
}

/** Changes the scale on screen. A fitted image that keeps its scale stays fitted. */
function changedZoom(
  current: ImageZoom,
  fitted: number,
  change: (zoom: number) => number
): ImageZoom {
  const zoom = current === "fit" ? fitted : current;
  const next = change(zoom);
  return next === zoom ? current : next;
}

/** The scale on screen, read from the DOM: in `fit` only the layout knows it. */
function renderedScale(image: HTMLImageElement | null): number {
  if (!image || image.naturalWidth === 0) return 1;
  return image.getBoundingClientRect().width / image.naturalWidth || 1;
}

function anchorAt(image: HTMLImageElement, clientX: number, clientY: number): ZoomAnchor | null {
  const box = image.getBoundingClientRect();
  if (box.width === 0 || box.height === 0) return null;
  return {
    x: (clientX - box.left) / box.width,
    y: (clientY - box.top) / box.height,
    clientX,
    clientY,
  };
}

function centerAnchor(viewport: HTMLElement, image: HTMLImageElement): ZoomAnchor | null {
  const view = viewport.getBoundingClientRect();
  return anchorAt(image, view.left + view.width / 2, view.top + view.height / 2);
}

/**
 * Zoom and pan for one image inside a native scroll viewport. Zoom keeps the point under the
 * pointer (Cmd/Ctrl+wheel, pinch) or the viewport centre (buttons, keys) in place; panning
 * scrolls the viewport, so scrollbars, touch and arrow keys keep working.
 */
export function useImageZoom() {
  const [zoom, setZoom] = React.useState<ImageZoom>("fit");
  // What the image shows now, in `fit` too; `null` until the browser has measured it.
  const [scale, setScale] = React.useState<number | null>(null);
  const viewportRef = React.useRef<HTMLDivElement>(null);
  const imageRef = React.useRef<HTMLImageElement>(null);
  const anchorRef = React.useRef<ZoomAnchor | null>(null);
  const dragRef = React.useRef<{ x: number; y: number } | null>(null);

  React.useLayoutEffect(() => {
    const anchor = anchorRef.current;
    const viewport = viewportRef.current;
    const image = imageRef.current;
    anchorRef.current = null;
    if (!anchor || !viewport || !image || zoom === "fit") return;
    const box = image.getBoundingClientRect();
    viewport.scrollLeft += box.left + anchor.x * box.width - anchor.clientX;
    viewport.scrollTop += box.top + anchor.y * box.height - anchor.clientY;
  }, [zoom]);

  // The image box changes when it decodes, when the pane resizes and on every zoom.
  React.useEffect(() => {
    const image = imageRef.current;
    if (!image) return;
    const observer = new ResizeObserver(() => {
      setScale(image.naturalWidth === 0 ? null : renderedScale(image));
    });
    observer.observe(image);
    return () => observer.disconnect();
  }, []);

  // React wheel listeners are passive; Cmd/Ctrl+wheel and pinch must be cancelled before the
  // browser or Electron zooms the page. A plain wheel keeps scrolling the viewport.
  React.useEffect(() => {
    const viewport = viewportRef.current;
    if (!viewport) return;
    const onWheel = (event: WheelEvent) => {
      if (!event.ctrlKey && !event.metaKey) return;
      event.preventDefault();
      const image = imageRef.current;
      if (!image || image.naturalWidth === 0) return;
      const unit =
        event.deltaMode === WheelEvent.DOM_DELTA_PAGE
          ? viewport.clientHeight
          : event.deltaMode === WheelEvent.DOM_DELTA_LINE
            ? WHEEL_LINE_HEIGHT
            : 1;
      const pixels = event.deltaY * unit;
      const delta = Math.min(WHEEL_DELTA_LIMIT, Math.max(-WHEEL_DELTA_LIMIT, pixels));
      const fitted = renderedScale(image);
      anchorRef.current = anchorAt(image, event.clientX, event.clientY);
      setZoom(current => changedZoom(current, fitted, value => wheeledZoom(value, delta)));
    };
    viewport.addEventListener("wheel", onWheel, { passive: false });
    return () => viewport.removeEventListener("wheel", onWheel);
  }, []);

  const keepCenter = () => {
    const viewport = viewportRef.current;
    const image = imageRef.current;
    anchorRef.current = viewport && image ? centerAnchor(viewport, image) : null;
  };
  const step = (direction: 1 | -1) => {
    const fitted = renderedScale(imageRef.current);
    keepCenter();
    setZoom(current => changedZoom(current, fitted, value => steppedZoom(value, direction)));
  };
  const zoomTo = (next: ImageZoom) => {
    keepCenter();
    setZoom(next);
  };

  const onKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    // Modified keys stay with the browser, app shortcuts and page zoom.
    if (event.ctrlKey || event.metaKey || event.altKey) return;
    if (event.key === "+" || event.key === "=") step(1);
    else if (event.key === "-") step(-1);
    else if (event.key === "0") zoomTo("fit");
    else return;
    event.preventDefault();
  };
  const endDrag = () => {
    dragRef.current = null;
  };

  const shown = zoom === "fit" ? scale : zoom;

  return {
    zoom,
    scale: shown,
    zoomIn: () => step(1),
    zoomOut: () => step(-1),
    zoomTo,
    atMin: shown !== null && shown <= MIN_ZOOM,
    atMax: zoom !== "fit" && zoom >= MAX_ZOOM,
    viewportRef,
    imageRef,
    viewportHandlers: {
      onKeyDown,
      onPointerDown: (event: React.PointerEvent<HTMLDivElement>) => {
        // Touch pans natively; the mouse and pen drag the scroll position.
        if (zoom === "fit" || event.button !== 0 || event.pointerType === "touch") return;
        // A press on a scrollbar lands outside the client box and stays with the scrollbar.
        const box = event.currentTarget.getBoundingClientRect();
        if (event.clientX - box.left > event.currentTarget.clientWidth) return;
        if (event.clientY - box.top > event.currentTarget.clientHeight) return;
        event.currentTarget.setPointerCapture(event.pointerId);
        dragRef.current = { x: event.clientX, y: event.clientY };
      },
      onPointerMove: (event: React.PointerEvent<HTMLDivElement>) => {
        const last = dragRef.current;
        if (!last) return;
        event.currentTarget.scrollLeft -= event.clientX - last.x;
        event.currentTarget.scrollTop -= event.clientY - last.y;
        dragRef.current = { x: event.clientX, y: event.clientY };
      },
      onPointerUp: endDrag,
      onPointerCancel: endDrag,
      onLostPointerCapture: endDrag,
    },
  };
}
