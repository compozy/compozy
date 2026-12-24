import { primaryShortcutModifier } from "@/systems/os/lib/window-manager-shortcuts";
import type { BrowserTab, BrowserViewport } from "../types";
import type { BrowserPageFirstKeys, BrowserShell } from "./browser-shell-keys";
import type { BrowserWireInput } from "./browser-wire-client";

type BrowserBox = { width: number; height: number; zoom?: number };

// Fill already reports page dimensions. Fixed previews keep their configured size.
export function browserPageViewport(viewport: BrowserViewport, zoom = 1): BrowserViewport {
  if (viewport.mode === "fill" || zoom <= 0 || zoom === 1) return viewport;
  const css = (size: number) => Math.min(4096, Math.max(1, Math.round(size / zoom)));
  return { ...viewport, width: css(viewport.width), height: css(viewport.height) };
}

/** The page of a tab in its own CSS pixels, with the scale that it shows at. */
export function pageFrame({ runtime, viewport, zoom }: BrowserTab) {
  // The app scales a desktop page itself, and its viewport already has the page's size.
  const scale = runtime === "desktop" ? 1 : zoom || 1;
  const { width, height } = browserPageViewport(viewport, scale);
  return { width, height, zoom: scale };
}

// All offsets and dimensions are local CSS pixels. Only the backing store uses DPR.
export function browserFrameRect(box: BrowserBox, viewport: BrowserBox, fallbackScale = Infinity) {
  const scale = Math.min(
    viewport.zoom ?? fallbackScale,
    box.width / Math.max(1, viewport.width),
    box.height / Math.max(1, viewport.height)
  );
  const width = viewport.width * scale;
  const height = viewport.height * scale;
  return { left: (box.width - width) / 2, top: (box.height - height) / 2, width, height };
}

/**
 * The canvas for a page in `box`. A picture that differs only by the rounding of its size keeps its
 * own pixels, because a scale of one pixel makes all its text soft.
 */
export function browserCanvasSize(
  box: BrowserBox,
  viewport: BrowserBox,
  dpr: number,
  picture?: BrowserBox
) {
  // Only page zoom can enlarge a streamed page. Leave excess pane space empty.
  const frame = browserFrameRect(box, viewport, 1);
  const width = Math.round(frame.width * dpr);
  const height = Math.round(frame.height * dpr);
  const exact =
    !!picture && Math.abs(picture.width - width) <= 2 && Math.abs(picture.height - height) <= 2;
  if (!exact) return { frame, width, height, exact };
  const css = { width: picture.width / dpr, height: picture.height / dpr };
  return {
    frame: { left: (box.width - css.width) / 2, top: (box.height - css.height) / 2, ...css },
    width: picture.width,
    height: picture.height,
    exact,
  };
}

export function browserPoint(
  el: Element,
  point: { clientX: number; clientY: number },
  viewport: BrowserBox
) {
  const bounds = el.getBoundingClientRect();
  const box = browserFrameRect(bounds, viewport);
  const scale = (p: number, length: number, full: number) =>
    Math.max(0, Math.min(full - 1, Math.floor((p * full) / Math.max(1, length))));
  return {
    x: scale(point.clientX - bounds.left - box.left, box.width, viewport.width),
    y: scale(point.clientY - bounds.top - box.top, box.height, viewport.height),
  };
}

/** Where a point of the page is in the window. `bounds` is the box that holds the page. */
export function browserClientPoint(
  bounds: DOMRect,
  point: { x: number; y: number },
  viewport: BrowserBox
) {
  const frame = browserFrameRect(bounds, viewport, 1);
  return {
    x: bounds.left + frame.left + (point.x * frame.width) / Math.max(1, viewport.width),
    y: bounds.top + frame.top + (point.y * frame.height) / Math.max(1, viewport.height),
  };
}

function modifiers(e: Pick<MouseEvent, "altKey" | "ctrlKey" | "metaKey" | "shiftKey">) {
  return Number(e.altKey) + 2 * Number(e.ctrlKey) + 4 * Number(e.metaKey) + 8 * Number(e.shiftKey);
}
const pageCursors = new Set([
  "auto",
  "default",
  "none",
  "context-menu",
  "help",
  "pointer",
  "progress",
  "wait",
  "cell",
  "crosshair",
  "text",
  "vertical-text",
  "alias",
  "copy",
  "move",
  "no-drop",
  "not-allowed",
  "grab",
  "grabbing",
  "all-scroll",
  "col-resize",
  "row-resize",
  "n-resize",
  "e-resize",
  "s-resize",
  "w-resize",
  "ne-resize",
  "nw-resize",
  "se-resize",
  "sw-resize",
  "ew-resize",
  "ns-resize",
  "nesw-resize",
  "nwse-resize",
  "zoom-in",
  "zoom-out",
]);
export function browserCursor(css: string) {
  return pageCursors.has(css) ? css : "default";
}

type MouseInput = Extract<BrowserWireInput, { type: "mouse" }>;
type KeyInput = Extract<BrowserWireInput, { type: "key" }>;
type WheelInput = Extract<BrowserWireInput, { type: "wheel" }>;
type Send = (input: BrowserWireInput) => boolean;
/** The shell commands that have a key, and the one that waits for the page. */
type ShellKeys = { match: BrowserShell["match"]; pageFirst: BrowserPageFirstKeys };

/** Keys of the Browser window, and the paste that the browser turns into text. */
const windowKeys = new Set(["v", "l", "f", "r", "+", "-", "0", "="]);

/** Adds one event to the wheel steps that wait for the next frame. */
function wheelStep(
  el: Element,
  event: WheelEvent,
  viewport: BrowserBox,
  waiting?: WheelInput
): WheelInput {
  const frame = browserFrameRect(el.getBoundingClientRect(), viewport);
  const unit = event.deltaMode === 1 ? 16 : 1;
  const delta = (amount: number, axis: number, length: number) =>
    amount * axis * (event.deltaMode === 2 ? 1 : unit / Math.max(1, length));
  return {
    type: "wheel",
    ...browserPoint(el, event, viewport),
    modifiers: modifiers(event),
    deltaX: (waiting?.deltaX ?? 0) + delta(event.deltaX, viewport.width, frame.width),
    deltaY: (waiting?.deltaY ?? 0) + delta(event.deltaY, viewport.height, frame.height),
  };
}

/** Scrolls a page without a change of its control. */
export function installPassiveWheel(el: HTMLElement, viewport: BrowserBox, send: Send) {
  const controller = new AbortController();
  let wheel: WheelInput | undefined;
  let scheduled: number | undefined;
  const flush = () => {
    scheduled = undefined;
    if (wheel) send({ ...wheel, type: "passive_action", action: "wheel" });
    wheel = undefined;
  };
  el.addEventListener(
    "wheel",
    event => {
      event.preventDefault();
      wheel = wheelStep(el, event, viewport, wheel);
      scheduled ??= requestAnimationFrame(flush);
    },
    { signal: controller.signal, passive: false }
  );
  return () => {
    controller.abort();
    if (scheduled !== undefined) cancelAnimationFrame(scheduled);
  };
}

/** Asks for the page's menu. The daemon does not take control for a right-click. */
export function sendPageMenuClick(
  el: Element,
  event: Pick<MouseEvent, "clientX" | "clientY" | "altKey" | "ctrlKey" | "metaKey" | "shiftKey">,
  viewport: BrowserBox,
  send: Send
) {
  const click = {
    type: "mouse",
    button: "right",
    clickCount: 1,
    modifiers: modifiers(event),
    ...browserPoint(el, event, viewport),
  } as const;
  return (
    send({ ...click, action: "mousePressed", buttons: 2 }) &&
    send({ ...click, action: "mouseReleased", buttons: 0 })
  );
}

function installKeyboard(
  proxy: HTMLTextAreaElement,
  send: Send,
  signal: AbortSignal,
  shell?: ShellKeys
) {
  const pressed = new Map<string, KeyInput>();
  const reset = () => {
    proxy.value = "\u200b";
    proxy.setSelectionRange(1, 1);
  };
  reset();
  let composing = false;
  let committed = "";
  const key = (event: KeyboardEvent) => {
    if (
      event.isComposing ||
      composing ||
      event.keyCode === 229 ||
      ["Process", "Dead"].includes(event.key)
    )
      return;
    const command = (event.ctrlKey || event.metaKey) && !event.getModifierState("AltGraph");
    const up = event.type === "keyup";
    const shortcut = up ? undefined : shell?.match(event);
    if (
      shortcut ? shortcut.kind !== "page-first" : command && windowKeys.has(event.key.toLowerCase())
    )
      return;
    if (event.shiftKey && event.key === "Escape") {
      proxy.blur();
      return;
    }
    const id = event.code || event.key;
    if (up && !pressed.has(id)) return;
    event.preventDefault();
    const asks = shell?.pageFirst.supported && shortcut && !event.repeat;
    const text =
      up || command || asks
        ? ""
        : event.key === "Enter"
          ? "\r"
          : Array.from(event.key).length === 1
            ? event.key
            : "";
    const input: KeyInput = {
      type: "key",
      action: up ? "keyUp" : text ? "keyDown" : "rawKeyDown",
      key: event.key,
      code: event.code,
      text,
      windowsVirtualKeyCode: event.keyCode,
      modifiers: modifiers(event),
    };
    if (up) pressed.delete(id);
    const sent = send(
      asks ? { ...input, shortcut_id: shell.pageFirst.expect(proxy, shortcut.run) } : input
    );
    if (sent && !up) pressed.set(id, input);
    else if (asks) shell.pageFirst.clear();
  };
  const insert = (text: string) => {
    if (text) send({ type: "text", text });
    reset();
  };
  // A composition or paste can emit another input event in the same task.
  const commit = (text: string) => {
    committed = text;
    insert(text);
    queueMicrotask(() => {
      committed = "";
    });
  };
  proxy.addEventListener("keydown", key, { signal });
  proxy.addEventListener("keyup", key, { signal });
  proxy.addEventListener(
    "compositionstart",
    () => {
      composing = true;
      committed = "";
    },
    { signal }
  );
  proxy.addEventListener(
    "compositionend",
    event => {
      composing = false;
      commit(event.data);
    },
    { signal }
  );
  proxy.addEventListener(
    "paste",
    event => {
      event.preventDefault();
      commit(event.clipboardData?.getData("text/plain") ?? "");
    },
    { signal }
  );
  proxy.addEventListener(
    "input",
    event => {
      if (composing) return;
      const text =
        (event instanceof InputEvent ? event.data : null) ?? proxy.value.replace("\u200b", "");
      if (text !== committed) insert(text);
      else reset();
      committed = "";
    },
    { signal }
  );
  return () => {
    for (const input of pressed.values())
      send({ ...input, action: "keyUp", text: "", modifiers: 0 });
    pressed.clear();
    composing = false;
    committed = "";
    reset();
  };
}

export function installBrowserInput(
  el: HTMLCanvasElement,
  viewport: BrowserViewport,
  send: Send,
  proxy: HTMLTextAreaElement,
  shell?: ShellKeys
) {
  const controller = new AbortController();
  const { signal } = controller;
  const pointing = new AbortController();
  const releaseKeys = installKeyboard(proxy, send, signal, shell);
  const buttons = new Map<number, MouseInput>();
  let move: MouseInput | undefined;
  let wheel: WheelInput | undefined;
  let scheduled: number | undefined;
  const flush = () => {
    if (scheduled !== undefined) cancelAnimationFrame(scheduled);
    scheduled = undefined;
    if (move) send(move);
    if (wheel) send(wheel);
    move = undefined;
    wheel = undefined;
  };
  const schedule = () => {
    scheduled ??= requestAnimationFrame(flush);
  };
  const releaseButtons = () => {
    flush();
    for (const input of buttons.values())
      send({ ...input, action: "mouseReleased", buttons: 0, modifiers: 0 });
    buttons.clear();
  };
  const release = () => {
    releaseButtons();
    releaseKeys();
  };
  const focus = () => proxy.focus({ preventScroll: true });
  el.addEventListener("focus", focus, { signal });
  // Take control focuses the page before this input exists, and that focus event is over.
  if (document.activeElement === el) focus();
  // The first press takes control and installs this input again, so only the focus ends the wait.
  const leave = () => {
    shell?.pageFirst.clear();
    release();
  };
  proxy.addEventListener("blur", leave, { signal });
  window.addEventListener("blur", leave, { signal });
  el.addEventListener("lostpointercapture", releaseButtons, { signal: pointing.signal });
  el.addEventListener("pointercancel", releaseButtons, { signal: pointing.signal });
  const isMac = primaryShortcutModifier(navigator.platform) === "meta";
  // On a Mac, Control with the left button is a secondary click until that button goes up.
  let secondary = false;
  const mouse = (
    event: MouseEvent,
    action: MouseInput["action"],
    clickCount: number
  ): MouseInput => {
    const input: MouseInput = {
      type: "mouse",
      action,
      ...browserPoint(el, event, viewport),
      modifiers: modifiers(event),
      button:
        action === "mouseMoved" && !event.buttons
          ? "none"
          : (["left", "middle", "right", "back", "forward"][event.button] ??
            (event.buttons === 2 ? "right" : "left")),
      buttons: event.buttons,
      clickCount,
    };
    if (!secondary || input.button !== "left") return input;
    return {
      ...input,
      button: "right",
      buttons: event.buttons & 1 ? (event.buttons & ~1) | 2 : event.buttons,
      modifiers: input.modifiers & ~2,
    };
  };
  const press = (event: MouseEvent) => {
    flush();
    if (event.button === 0) secondary = isMac && event.ctrlKey;
    const input = mouse(event, "mousePressed", Math.max(1, event.detail));
    if (send(input)) buttons.set(event.button, input);
  };
  let awaitingMouse: number | undefined;
  const pointer = (event: PointerEvent) => {
    if (event.type === "pointermove") {
      move = mouse(event, "mouseMoved", 0);
      for (const held of buttons.values()) {
        held.x = move.x;
        held.y = move.y;
      }
      schedule();
      return;
    }
    if (event.type === "pointerdown") {
      focus();
      el.setPointerCapture(event.pointerId);
      // Only `mousedown` has the click count of the system. A canceled `pointerdown` stops it.
      if (event.pointerType === "mouse") {
        awaitingMouse = event.button;
        return;
      }
      event.preventDefault();
      press(event);
      return;
    }
    const held = buttons.get(event.button);
    if (!held) return;
    flush();
    buttons.delete(event.button);
    send(mouse(event, "mouseReleased", held.clickCount));
    if (event.button === 0) secondary = false;
  };
  el.addEventListener(
    "mousedown",
    event => {
      event.preventDefault();
      if (awaitingMouse !== event.button) return;
      awaitingMouse = undefined;
      press(event);
    },
    { signal: pointing.signal }
  );
  el.addEventListener("pointerdown", pointer, { signal: pointing.signal });
  el.addEventListener("pointerup", pointer, { signal: pointing.signal });
  el.addEventListener("pointermove", pointer, { signal });
  el.addEventListener("contextmenu", e => e.preventDefault(), { signal });
  el.addEventListener(
    "wheel",
    event => {
      event.preventDefault();
      wheel = wheelStep(el, event, viewport, wheel);
      schedule();
    },
    { signal, passive: false }
  );
  /** After a size change, the keys, the moves and the scroll stay until the next picture. */
  return ({ resized = false } = {}) => {
    pointing.abort();
    // Control can change between the pointer event and the next frame.
    move = undefined;
    wheel = undefined;
    if (resized) {
      releaseButtons();
      return;
    }
    controller.abort();
    release();
  };
}
