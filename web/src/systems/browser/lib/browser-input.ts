import type { BrowserViewport } from "../types";
import type { BrowserWireInput } from "./browser-wire-client";

type BrowserBox = { width: number; height: number };

// All offsets and dimensions are local CSS pixels. Only the backing store uses DPR.
export function browserFrameRect(box: BrowserBox, viewport: BrowserBox) {
  const scale = Math.min(
    box.width / Math.max(1, viewport.width),
    box.height / Math.max(1, viewport.height)
  );
  const width = viewport.width * scale;
  const height = viewport.height * scale;
  return { left: (box.width - width) / 2, top: (box.height - height) / 2, width, height };
}

export function browserCanvasSize(box: BrowserBox, viewport: BrowserBox, dpr: number) {
  const frame = browserFrameRect(box, viewport);
  return {
    frame,
    width: Math.round(frame.width * dpr),
    height: Math.round(frame.height * dpr),
  };
}

export function browserPoint(
  el: Element,
  point: { clientX: number; clientY: number },
  viewport: BrowserViewport
) {
  const box = el.getBoundingClientRect();
  const scale = (p: number, length: number, full: number) =>
    Math.max(0, Math.min(full - 1, Math.floor((p * full) / Math.max(1, length))));
  return {
    x: scale(point.clientX - box.left, box.width, viewport.width),
    y: scale(point.clientY - box.top, box.height, viewport.height),
  };
}
function modifiers(e: MouseEvent | KeyboardEvent) {
  return Number(e.altKey) + 2 * Number(e.ctrlKey) + 4 * Number(e.metaKey) + 8 * Number(e.shiftKey);
}
export function installBrowserInput(
  el: HTMLCanvasElement,
  viewport: BrowserViewport,
  send: (input: BrowserWireInput) => boolean
) {
  const controller = new AbortController();
  const { signal } = controller;
  const position = (event: MouseEvent) => ({
    ...browserPoint(el, event, viewport),
    modifiers: modifiers(event),
  });
  function mouse(e: PointerEvent) {
    if (e.type === "pointerdown") {
      el.focus();
      el.setPointerCapture(e.pointerId);
    }
    const moving = e.type === "pointermove";
    const action = moving
      ? "mouseMoved"
      : e.type === "pointerdown"
        ? "mousePressed"
        : "mouseReleased";
    send({
      type: "mouse",
      action,
      ...position(e),
      button:
        moving && e.buttons === 0
          ? "none"
          : (["left", "middle", "right", "back", "forward"][e.button] ??
            (e.buttons === 2 ? "right" : "left")),
      buttons: e.buttons,
      clickCount: moving ? 0 : Math.max(1, e.detail),
    });
  }
  el.addEventListener("pointerdown", mouse, { signal });
  el.addEventListener("pointermove", mouse, { signal });
  el.addEventListener("pointerup", mouse, { signal });
  el.addEventListener("pointercancel", mouse, { signal });
  el.addEventListener("contextmenu", event => event.preventDefault(), { signal });
  el.addEventListener(
    "wheel",
    event => {
      event.preventDefault();
      const factor = event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? viewport.height : 1;
      send({
        type: "wheel",
        ...position(event),
        deltaX: event.deltaX * factor,
        deltaY: event.deltaY * factor,
      });
    },
    { signal, passive: false }
  );
  function key(e: KeyboardEvent) {
    if (e.isComposing || e.key === "Process" || e.key === "Dead") return;
    const command = e.metaKey || e.ctrlKey;
    if (command && ["v", "l", "f", "r", "w", "t", "+", "-", "0", "="].includes(e.key.toLowerCase()))
      return;
    if (e.key === "Tab" && e.shiftKey) return;
    e.preventDefault();
    const up = e.type === "keyup";
    const text =
      up || command || e.altKey ? "" : e.key === "Enter" ? "\r" : e.key.length === 1 ? e.key : "";
    send({
      type: "key",
      action: up ? "keyUp" : text ? "keyDown" : "rawKeyDown",
      key: e.key,
      code: e.code,
      text,
      modifiers: modifiers(e),
    });
  }
  el.addEventListener("keydown", key, { signal });
  el.addEventListener("keyup", key, { signal });
  el.addEventListener(
    "paste",
    event => {
      event.preventDefault();
      const text = event.clipboardData?.getData("text/plain");
      if (text) send({ type: "text", text });
    },
    { signal }
  );
  el.addEventListener(
    "compositionend",
    event => {
      if (event.data) send({ type: "text", text: event.data });
    },
    { signal }
  );
  return () => controller.abort();
}
