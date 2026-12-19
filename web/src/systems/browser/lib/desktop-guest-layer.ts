import { subscribeToBrowser, type BrowserDesktopBridge } from "./browser-desktop";

interface Slot {
  element: HTMLElement;
  fill: boolean;
  failure: (message: string) => void;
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
  #ready = false;
  #fill: boolean | undefined;
  #failure = "";
  #frame = 0;
  #retry: ReturnType<typeof setTimeout> | undefined;
  #observer = new ResizeObserver(() => this.present());
  #changes = new MutationObserver(() => this.schedule());

  constructor(bridge: BrowserDesktopBridge, id: string) {
    this.#bridge = bridge;
    this.#id = id;
    this.#stage.className = "fixed overflow-hidden";
    this.#stage.dataset.browserGuest = id;
    this.present();
    document.body.append(this.#stage);
    this.#subscriptions = [
      subscribeToBrowser(bridge, id, "release", () => this.dispose()),
      subscribeToBrowser(bridge, id, "open_tab", () => this.attach()),
      subscribeToBrowser(bridge, id, "crash", data => {
        clearTimeout(this.#retry);
        this.fail(data.exhausted ? "The tab stopped responding." : "Reconnecting…");
        if (!data.exhausted) this.#retry = setTimeout(() => this.attach(), Number(data.delay));
      }),
    ];
  }

  fail(message: string) {
    this.#failure = message;
    for (const slot of this.slots) slot.failure(message);
    this.present();
  }

  attach() {
    const attempt = ++this.#attempt;
    clearTimeout(this.#retry);
    this.#ready = false;
    this.#fill = undefined;
    this.#stage.replaceChildren();
    this.fail("");
    void this.#bridge
      .authorize(this.#id)
      .then(({ src, partition }) => {
        if (this.#attempt !== attempt) return;
        const guest = document.createElement("webview");
        guest.className = "flex size-full";
        guest.setAttribute("partition", partition);
        guest.setAttribute("src", src);
        guest.addEventListener(
          "dom-ready",
          () => {
            if (attempt !== this.#attempt) return;
            this.#ready = true;
            this.present();
          },
          { once: true }
        );
        this.#stage.append(guest);
      })
      .catch(() => {
        if (this.#attempt === attempt) this.fail("Could not attach the desktop tab.");
      });
  }

  readonly schedule = () => {
    if (!this.#frame)
      this.#frame = requestAnimationFrame(() => {
        this.#frame = 0;
        this.present();
      });
  };

  present() {
    const active = Array.from(this.slots)
      .reverse()
      .find(
        ({ element }) =>
          element.isConnected &&
          element.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true }) &&
          element.clientWidth &&
          element.clientHeight
      );
    const el = active?.element;
    const stage = this.#stage;
    if (!el || this.#failure) {
      stage.inert = true;
      Object.assign(stage.style, {
        left: "-100000px",
        top: "0px",
        opacity: "0",
        pointerEvents: "none",
      });
      return;
    }
    if (this.#ready && active && this.#fill !== active.fill) {
      this.#fill = active.fill;
      const attempt = this.#attempt;
      void this.#bridge.setFill(this.#id, active.fill).catch(() => {
        if (attempt === this.#attempt) this.#fill = undefined;
      });
    }
    const rect = el.getBoundingClientRect();
    stage.inert = el.inert || !!el.closest("[inert]");
    Object.assign(stage.style, {
      left: rect.left + "px",
      top: rect.top + "px",
      width: rect.width + "px",
      height: rect.height + "px",
      opacity: "1",
      pointerEvents: stage.inert ? "none" : "auto",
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
    this.present();
  }

  lease(slot: Slot) {
    this.slots.add(slot);
    slot.failure(this.#failure);
    this.observe();
    return () => {
      this.slots.delete(slot);
      this.observe();
    };
  }

  dispose() {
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

export function retryDesktopGuest(id: string) {
  guests.get(id)?.attach();
}
