import { isRenderedElement, SCROLL_RESTORE_EVENT } from "@/lib/scroll-owner";
import { subscribeToBrowser, type BrowserDesktopBridge } from "./browser-desktop";
import { browserFrameRect } from "./browser-input";
import { subscribeDesktopDownloads } from "./desktop-downloads";
import { lendKeyboard, lendsKeyboardTo, returnKeyboard } from "./desktop-keyboard";

export type DesktopGuestFailure = "reconnecting" | "unresponsive" | "attach";

interface Slot {
  element: HTMLElement;
  ready: boolean;
  preview: { width: number; height: number } | undefined;
  zoom: number;
  /** The layer for the modals of the window, and the pane that gives its place. */
  overlays?: { layer: HTMLElement; pane: HTMLElement };
  failure: (failure: DesktopGuestFailure | undefined) => void;
}

function isShown(element: HTMLElement) {
  return (
    isRenderedElement(element) &&
    element.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true })
  );
}

/** Keeps the modals on their window. They hide with it and accept no input while it is inert. */
function placeOverlays({ overlays }: Slot) {
  if (!overlays) return;
  const { layer, pane } = overlays;
  const { left, top, width, height } = pane.getBoundingClientRect();
  layer.inert = !!pane.closest("[inert]");
  Object.assign(layer.style, {
    visibility: isShown(pane) ? "visible" : "hidden",
    left: left + "px",
    top: top + "px",
    width: width + "px",
    height: height + "px",
  });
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
  #failure: DesktopGuestFailure | undefined;
  #frame = 0;
  #retry: ReturnType<typeof setTimeout> | undefined;
  #observer = new ResizeObserver(() => this.present());
  #changes = new MutationObserver(changes => {
    if (changes.some(change => change.attributeName === "inert")) this.present();
    else this.schedule();
  });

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

  readonly schedule = () => {
    if (!this.#frame)
      this.#frame = requestAnimationFrame(() => {
        this.#frame = 0;
        this.present();
      });
  };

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
    for (const slot of this.slots) placeOverlays(slot);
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
    if (!active || this.#failure) {
      if (document.fullscreenElement && stage.contains(document.fullscreenElement)) {
        void document.exitFullscreen().catch(() => undefined);
      }
      // Keep the place of the page. After a move out of the screen and back, Chromium can send the
      // pointer to the main document only, and a frame of another site gets no input.
      stage.style.visibility = "hidden";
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
    this.#observer.disconnect();
    this.#changes.disconnect();
    window.removeEventListener("scroll", this.schedule, true);
    window.removeEventListener("resize", this.schedule);
    document.removeEventListener("transitionend", this.schedule, true);
    if (this.slots.size) {
      window.addEventListener("scroll", this.schedule, true);
      window.addEventListener("resize", this.schedule);
      document.addEventListener("transitionend", this.schedule, true);
      for (const { element } of this.slots) {
        for (let node: HTMLElement | null = element; node; node = node.parentElement) {
          this.#observer.observe(node);
          this.#changes.observe(node, {
            attributes: true,
            attributeFilter: ["class", "style", "hidden", "inert", "aria-hidden"],
          });
        }
      }
    }
    // A slot comes and goes in the layout effects of its window.
    this.present(true);
  }

  lease(slot: Slot) {
    const placed = () => this.observe();
    slot.element.addEventListener(SCROLL_RESTORE_EVENT, placed);
    this.slots.add(slot);
    slot.failure(this.#failure);
    this.observe();
    return () => {
      slot.element.removeEventListener(SCROLL_RESTORE_EVENT, placed);
      this.slots.delete(slot);
      if (this.#released && !this.slots.size) this.dispose();
      else this.observe();
    };
  }

  dispose() {
    returnKeyboard(this.#stage);
    ++this.#attempt;
    clearTimeout(this.#retry);
    cancelAnimationFrame(this.#frame);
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

/** The native page, which stays in its own stage when its window changes panes. */
export function desktopGuestElement(id: string) {
  return document.querySelector<HTMLElement>(`[data-browser-guest="${CSS.escape(id)}"] webview`);
}

export function retryDesktopGuest(id: string) {
  guests.get(id)?.attach();
}
