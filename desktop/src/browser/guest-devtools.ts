import type { WebContents } from "electron";

import type { Frame } from "./frame-tree";
import type { GuestDisplay } from "./guest-display";

type Params = Record<string, unknown>;

interface DevToolsHost {
  closed: () => boolean;
  emit: (type: string, data: Params) => void;
  /** DevTools takes the debugger next. */
  opening: () => void;
  detached: () => void;
  /** Reports the current document of the main frame. */
  document: (frame: Frame) => void;
  display: GuestDisplay;
}

// Match the daemon: it reads request metadata only, so the page keeps no response bodies.
const networkMetadataOnly = {
  maxTotalBufferSize: 0,
  maxResourceBufferSize: 0,
  maxPostDataSize: 0,
};

/** Settings of the daemon that Chromium drops with the debugger session. */
const sessionSettings = new Set([
  "DOM.enable",
  "Overlay.enable",
  "Emulation.setEmulatedMedia",
  "Emulation.setTouchEmulationEnabled",
]);

/** Gives the debugger of a page to DevTools, and prepares it again for the daemon afterwards. */
export class GuestDevTools {
  readonly #guest: WebContents;
  readonly #host: DevToolsHost;
  readonly #settings = new Map<string, Params>();
  #pageBinding: Params | undefined;
  #pageScript: Params | undefined;
  #frames: Params | undefined;
  #revision = 0;
  #inspecting = false;
  #open = false;
  #resuming: Promise<void> | undefined;

  constructor(guest: WebContents, host: DevToolsHost) {
    this.#guest = guest;
    this.#host = host;
    guest.on("devtools-opened", () => {
      if (host.closed() || this.#inspecting) return;
      this.#inspecting = true;
      this.#revision++;
      this.#open = true;
      host.emit("devtools", { open: true });
      host.opening();
      if (guest.debugger.isAttached()) guest.debugger.detach();
      host.detached();
    });
    guest.on("devtools-closed", () => {
      if (!this.#inspecting) return;
      this.#inspecting = false;
      this.#resuming = this.#resume(++this.#revision);
    });
  }

  /** Stays set after DevTools closes until the daemon can use the debugger again. */
  get open(): boolean {
    return this.#open;
  }

  /** Closes DevTools and waits for the debugger. `open` stays set if the debugger did not return. */
  async end(): Promise<void> {
    if (this.#inspecting) {
      const { promise, resolve } = Promise.withResolvers<void>();
      this.#guest.once("devtools-closed", () => resolve());
      this.#guest.closeDevTools();
      await promise;
    }
    await this.#resuming;
  }

  /** Keeps a command of the main session that the next debugger session needs. */
  remember(method: string, params: Params | undefined): void {
    if (sessionSettings.has(method)) this.#settings.set(method, params ?? {});
    if (method === "Target.setAutoAttach") this.#frames = params;
    // Replay only the daemon's isolated page observer after a debugger detach.
    if (method === "Runtime.addBinding" && params?.executionContextName === "compozy.page")
      this.#pageBinding = params;
    if (method === "Page.addScriptToEvaluateOnNewDocument" && params?.worldName === "compozy.page")
      this.#pageScript = params;
  }

  async #resume(revision: number) {
    const { closed, emit, display } = this.#host;
    if (closed()) return;
    const ended = () => closed() || revision !== this.#revision;
    const debug = this.#guest.debugger;
    try {
      if (!debug.isAttached()) debug.attach("1.3");
      await debug.sendCommand("Page.enable", {});
      if (ended()) return;
      // The daemon resets the page context on navigation. Runtime.enable then reports the isolated
      // worlds that already exist in the current document.
      const { frameTree } = await debug.sendCommand("Page.getFrameTree");
      if (ended()) return;
      if (frameTree?.frame) this.#host.document(frameTree.frame);
      for (const [method, params] of [
        ["Network.enable", networkMetadataOnly],
        ["Runtime.enable", {}],
        ["Log.enable", {}],
        ["Runtime.addBinding", this.#pageBinding],
        ["Page.addScriptToEvaluateOnNewDocument", this.#pageScript],
        ["Page.setInterceptFileChooserDialog", { enabled: true }],
        ...this.#settings,
      ] as const) {
        if (!params) continue;
        await debug.sendCommand(method, params);
        if (ended()) return;
      }
      await display.restore();
      if (ended()) return;
      this.#open = false;
      emit("devtools", { open: false });
      display.report();
      // Chromium reports each frame again. The daemon prepares a frame at once, so it needs the
      // debugger first.
      if (this.#frames)
        await debug.sendCommand("Target.setAutoAttach", this.#frames).catch(() => undefined);
    } catch {
      if (!ended()) emit("devtools", { open: true });
    }
  }
}
