import { SCROLL_RESTORE_EVENT } from "@/lib/scroll-owner";
import { subscribeToBrowser, type BrowserDesktopBridge } from "./browser-desktop";
import { browserFrameRect } from "./browser-input";
import { subscribeDesktopDownloads } from "./desktop-downloads";
import { isShown, watchPlace } from "./desktop-place";
import { lendKeyboard, lendsKeyboardTo, returnKeyboard } from "./desktop-keyboard";

export type DesktopGuestFailure = "reconnecting" | "unresponsive" | "attach";

interface Slot {
  element: HTMLElement;
  ready: boolean;
  preview: { width: number; height: number } | undefined;
  zoom: number;
  /** An opaque card of the window covers the page. */
  covered?: boolean;
  failure: (failure: DesktopGuestFailure | undefined) => void;
}

function guestLayout({ element, preview }: Slot) {
  const box = element.getBoundingClientRect();
  if (!preview) return { width: element.clientWidth, height: element.clientHeight, rect: box };
  // Keep the guest at the requested CSS size. Fit its display to the same frame as the cursor.
  const frame = browserFrameRect(box, preview);
  return {
    ...preview,
    rect: new DOMRect(box.left + frame.left, box.top + frame.top, frame.width, frame.height),
  };
}

// Moving a webview to another DOM parent destroys the Electron guest. Only the
// slot moves. Each mounted slot holds one lease until its layout cleanup.
const guests = new Map<string, DesktopGuest>();
const slotListeners = new Set<() => void>();

function slotsChanged() {
  for (const listener of slotListeners) listener();
}

class DesktopGuest {
  readonly slots = new Set<Slot>();
  readonly #stage = document.createElement("div");
  readonly #subscriptions: (() => void)[];
  readonly #bridge: BrowserDesktopBridge;
  readonly #id: string;
  #attempt = 0;
  #released = false;
  #retryAt = 0;
  #ready = false;
  #agentActive = false;
  #fill: boolean | undefined;
  #zoom: number | undefined;
  #place: string | undefined;
  #failure: DesktopGuestFailure | undefined;
  #retry: ReturnType<typeof setTimeout> | undefined;
  #unwatch: (() => void) | undefined;

  constructor(bridge: BrowserDesktopBridge, id: string) {
    this.#bridge = bridge;
    this.#id = id;
    this.#stage.className = "fixed overflow-hidden";
    this.#stage.dataset.browserGuest = id;
    this.present();
    document.body.append(this.#stage);
    this.#subscriptions = [
      subscribeDesktopDownloads(bridge, id),
      subscribeToBrowser(bridge, id, "turn", data => {
        this.#agentActive = data.active === true;
        this.present();
      }),
      subscribeToBrowser(bridge, id, "shortcut", data => {
        if (this.#stage.inert || typeof data.key !== "string" || typeof data.meta !== "boolean")
          return;
        if (typeof data.code === "string") {
          // The shell's listeners are on the document and on the window.
          (this.#stage.querySelector("webview") ?? document.body).dispatchEvent(
            new KeyboardEvent("keydown", {
              key: data.key,
              code: data.code,
              altKey: data.alt === true,
              ctrlKey: data.control === true,
              metaKey: data.meta,
              shiftKey: data.shift === true,
              bubbles: true,
              cancelable: true,
            })
          );
          return;
        }
        // An app without a keymap sends the key alone.
        window.dispatchEvent(
          new KeyboardEvent("keydown", {
            key: data.key,
            metaKey: data.meta,
            ctrlKey: !data.meta,
            shiftKey: data.key === "+",
            cancelable: true,
          })
        );
      }),
      subscribeToBrowser(bridge, id, "release", () => this.release()),
      subscribeToBrowser(bridge, id, "disconnected", () => {
        ++this.#attempt;
        this.#retryAt = 0;
        clearTimeout(this.#retry);
        this.#stage.replaceChildren();
        this.fail("reconnecting");
      }),
      subscribeToBrowser(bridge, id, "open_tab", () => {
        clearTimeout(this.#retry);
        if (!Number.isFinite(this.#retryAt)) return;
        const delay = this.#retryAt - Date.now();
        if (delay > 0) this.#retry = setTimeout(() => this.attach(), delay);
        else this.attach();
      }),
      subscribeToBrowser(bridge, id, "crash", data => {
        clearTimeout(this.#retry);
        this.fail(data.exhausted ? "unresponsive" : "reconnecting");
        this.#retryAt = data.exhausted ? Infinity : Date.now() + Number(data.delay);
      }),
    ];
    if (bridge.lendsKeyboard)
      this.#subscriptions.push(
        subscribeToBrowser(bridge, id, "keyboard", data => {
          if (data.page === true) lendKeyboard(this.#stage);
          else returnKeyboard(this.#stage);
        })
      );
  }

  fail(failure: DesktopGuestFailure | undefined) {
    this.#failure = failure;
    for (const slot of this.slots) slot.failure(failure);
    this.present();
  }

  /** The page sleeps or closed. A window that still has a place for it keeps the stage to wake it. */
  release() {
    this.#released = true;
    if (!this.slots.size) return this.dispose();
    ++this.#attempt;
    this.#retryAt = 0;
    clearTimeout(this.#retry);
    this.#ready = false;
    this.#stage.replaceChildren();
    this.fail(undefined);
  }

  attach() {
    this.#released = false;
    this.#retryAt = 0;
    const attempt = ++this.#attempt;
    clearTimeout(this.#retry);
    this.#ready = false;
    this.#agentActive = false;
    this.#fill = undefined;
    this.#place = undefined;
    this.#stage.replaceChildren();
    this.fail(undefined);
    void this.#bridge
      .authorize(this.#id)
      .then(({ src, partition }) => {
        if (this.#attempt !== attempt) return;
        const guest = document.createElement("webview");
        guest.className = "flex size-full";
        guest.setAttribute("partition", partition);
        guest.setAttribute("src", src);
        guest.addEventListener("dom-ready", () => {
          if (attempt !== this.#attempt) return;
          this.#ready = true;
          this.present();
        });
        this.#stage.append(guest);
      })
      .catch(() => {
        if (this.#attempt === attempt) this.fail("attach");
      });
  }

  /** Takes the keyboard from a page that accepts no input. */
  readonly #releaseKeyboard = () => {
    if (!this.#stage.inert) return;
    const focused = document.activeElement;
    if (focused instanceof HTMLElement && this.#stage.contains(focused)) focused.blur();
    // A hidden webview can retain native keyboard focus after DOM blur.
    void this.#bridge.releaseFocus?.(this.#id).catch(() => {
      // The window can close before Electron receives the request.
    });
  };

  /** `committing` is set when React can be in the middle of a commit. */
  present(committing = false) {
    const active = Array.from(this.slots)
      .reverse()
      .find(({ element }) => isShown(element) && element.clientWidth && element.clientHeight);
    const stage = this.#stage;
    const locked =
      !this.#ready ||
      !active?.ready ||
      this.#agentActive ||
      !!this.#failure ||
      active.element.inert ||
      !!active.element.closest("[inert]");
    const lostInput = this.#ready && !stage.inert;
    const ownsFocus = stage.contains(document.activeElement) && !lendsKeyboardTo(stage);
    stage.inert = locked;
    if (locked && (lostInput || ownsFocus)) {
      // React focuses the element that lost the focus during its commit again. Electron confirms
      // that focus of the webview later, and takes the keyboard from the field that got it next.
      if (committing) queueMicrotask(this.#releaseKeyboard);
      else this.#releaseKeyboard();
    }
    stage.style.pointerEvents = locked ? "none" : "auto";
    const covered = !active || active.covered || !!this.#failure;
    // Chromium throttles an undrawn webview, including screenshot requests. Keep its surface
    // composited at its original position while an agent uses it. Never expose it to input.
    const drawing = covered && this.#agentActive && this.#ready && !this.#failure;
    stage.style.opacity = drawing ? "0.001" : "";
    if (covered) {
      if (document.fullscreenElement && stage.contains(document.fullscreenElement)) {
        void document.exitFullscreen().catch(() => undefined);
      }
      // Keep the place of the page. After a move out of the screen and back, Chromium can send the
      // pointer to the main document only, and a frame of another site gets no input.
      stage.style.visibility = drawing ? "visible" : "hidden";
      // Electron hides a guest only when its embedder does not render it. With `visibility` alone,
      // a hidden page that no agent uses draws at the full rate.
      stage.style.display = drawing ? "" : "none";
      stage.style.clipPath = drawing ? "inset(0 calc(100% - 1px) calc(100% - 1px) 0)" : "";
      return;
    }
    const el = active.element;
    const fill = !active.preview;
    if (this.#ready && active.ready && (this.#fill !== fill || this.#zoom !== active.zoom)) {
      this.#fill = fill;
      this.#zoom = active.zoom;
      const attempt = this.#attempt;
      void this.#bridge.setDisplay(this.#id, fill, active.zoom).catch(() => {
        if (attempt === this.#attempt) this.#fill = undefined;
      });
    }
    const { rect, width, height } = guestLayout(active);
    const place = `${width}x${height}`;
    if (this.#ready && active.ready && fill && this.#place !== place) {
      this.#place = place;
      const attempt = this.#attempt;
      void this.#bridge.setPlace?.(this.#id, width, height).catch(() => {
        if (attempt === this.#attempt) this.#place = undefined;
      });
    }
    const scaleX = rect.width / width;
    const scaleY = rect.height / height;
    let top = 0,
      left = 0,
      right = 0,
      bottom = 0;
    for (let node = el.parentElement; node; node = node.parentElement) {
      const css = getComputedStyle(node);
      if (css.overflowX === "visible" && css.overflowY === "visible") continue;
      const clip = node.getBoundingClientRect();
      top = Math.max(top, (clip.top - rect.top) / scaleY);
      left = Math.max(left, (clip.left - rect.left) / scaleX);
      right = Math.max(right, (rect.right - clip.right) / scaleX);
      bottom = Math.max(bottom, (rect.bottom - clip.bottom) / scaleY);
    }
    Object.assign(stage.style, {
      display: "",
      visibility: "visible",
      left: rect.left + "px",
      top: rect.top + "px",
      width: width + "px",
      height: height + "px",
      transformOrigin: "top left",
      transform:
        Math.abs(rect.width - width) < 1 && Math.abs(rect.height - height) < 1
          ? "none"
          : `scale(${scaleX}, ${scaleY})`,
      clipPath: `inset(${top}px ${right}px ${bottom}px ${left}px)`,
    });
  }

  observe() {
    this.#unwatch?.();
    this.#unwatch = this.slots.size
      ? watchPlace(
          Array.from(this.slots, ({ element }) => element),
          () => this.present()
        )
      : undefined;
    // A slot comes and goes in the layout effects of its window.
    this.present(true);
  }

  lease(slot: Slot) {
    const placed = () => this.observe();
    slot.element.addEventListener(SCROLL_RESTORE_EVENT, placed);
    this.slots.add(slot);
    slot.failure(this.#failure);
    this.observe();
    slotsChanged();
    return () => {
      slot.element.removeEventListener(SCROLL_RESTORE_EVENT, placed);
      this.slots.delete(slot);
      if (this.#released && !this.slots.size) this.dispose();
      else this.observe();
      slotsChanged();
    };
  }

  dispose() {
    returnKeyboard(this.#stage);
    ++this.#attempt;
    clearTimeout(this.#retry);
    this.slots.clear();
    this.observe();
    for (const off of this.#subscriptions) off();
    this.#stage.remove();
    guests.delete(this.#id);
  }
}

export function leaseDesktopGuest(bridge: BrowserDesktopBridge, id: string, slot: Slot) {
  let guest = guests.get(id);
  if (!guest) {
    guest = new DesktopGuest(bridge, id);
    guests.set(id, guest);
    guest.attach();
  }
  return guest.lease(slot);
}

/** Calls `listener` when a window gets or loses its native page. */
export function watchDesktopSlots(listener: () => void) {
  slotListeners.add(listener);
  return () => {
    slotListeners.delete(listener);
  };
}

/** Whether one of these windows has a native page. */
export function holdsDesktopGuest(windowIds: readonly string[]) {
  const members = new Set(windowIds);
  return Array.from(guests.values()).some(({ slots }) =>
    Array.from(slots).some(({ element }) => {
      const window = element.closest<HTMLElement>("[data-window-id]");
      return members.has(window?.dataset.windowId ?? "");
    })
  );
}

/** The native page, which stays in its own stage when its window changes panes. */
export function desktopGuestElement(id: string) {
  return document.querySelector<HTMLElement>(`[data-browser-guest="${CSS.escape(id)}"] webview`);
}

export function retryDesktopGuest(id: string) {
  guests.get(id)?.attach();
}
