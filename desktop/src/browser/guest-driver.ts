import { findFrame, type Frame, type FrameTree } from "./frame-tree";
import { GuestActivity } from "./guest-activity";
import type { GuestGestures } from "./guest-gestures";
import type { BrowserChord } from "./browser-keymap";
import { GuestInput } from "./guest-input";
import { GuestShortcuts } from "./guest-shortcuts";
import type { WebContents } from "electron";

export interface Command {
  type: string;
  tab_id: string;
  driver_gen: number;
  epoch?: number;
  request_id?: string;
  method?: string;
  params?: Record<string, unknown>;
  expected_epoch?: number;
  cdp_session_id?: string;
  binding?: { frame_id: string; origin: string; document_gen: number; backend_node_id: number };
}

// Match the daemon: it reads request metadata only, so the page keeps no response bodies.
const networkMetadataOnly = {
  maxTotalBufferSize: 0,
  maxResourceBufferSize: 0,
  maxPostDataSize: 0,
};

export interface GuestOptions {
  /** Set when the daemon understands `input_activity`. */
  reportsInput?: boolean;
  /** The keys that the web shell uses now. */
  keymap?: () => readonly BrowserChord[] | undefined;
  gestures?: GuestGestures;
}

const mutation = /^(Input\.|Page\.navigate|DOM\.(focus|setFileInputFiles)|Runtime\.evaluate)/u;

type Emit = (type: string, data?: Record<string, unknown>) => void;

export class GuestDriver {
  readonly #guest: WebContents;
  readonly #emit: Emit;
  readonly #pending = new Set<Promise<unknown>>();
  readonly #keys = new Map<string, Record<string, unknown>>();
  readonly #buttons = new Map<string, Record<string, unknown>>();
  #pageBinding: Record<string, unknown> | undefined;
  #pageScript: Record<string, unknown> | undefined;
  readonly #documents = new Map<string, { loader: string; generation: number }>();
  #epoch = 1;
  #inputSeq = 0;
  #agentActive = false;
  #devTools = false;
  #draining = false;
  #awaitingFence = false;
  #closed = false;
  readonly #input: GuestInput;
  readonly #activity: GuestActivity | undefined;
  readonly #gestures: GuestGestures | undefined;
  readonly #shortcuts: GuestShortcuts;
  #toolsRevision = 0;
  #inspecting = false;
  #navigating: string | undefined = "";
  #size = "";
  #reporting = false;
  #resized = false;
  #humanActive = false;
  #nativeFill = true;
  #zoom: number | undefined;
  #lastMetrics: Record<string, unknown> | undefined;

  constructor(
    guest: WebContents,
    emit: Emit,
    { reportsInput, keymap, gestures }: GuestOptions = {}
  ) {
    this.#gestures = gestures;
    this.#guest = guest;
    this.#emit = emit;
    if (reportsInput) this.#activity = new GuestActivity(emit);
    guest.debugger.attach("1.3");
    guest.debugger.on("message", (_event, method, params, session) => {
      if (this.#closed) return;
      if (!session && method === "Page.frameResized") {
        this.#reportSize();
        return;
      }
      if (method === "Page.frameNavigated") {
        this.#record(params.frame);
        if (!session && !params.frame.parentId) this.#documentChanged(params.frame.loaderId);
      }
      this.#emit("cdp_event", { method, params, cdp_session_id: session });
    });
    guest.on("devtools-opened", () => {
      if (this.#closed || this.#inspecting) return;
      this.#inspecting = true;
      this.#toolsRevision++;
      this.#devTools = true;
      emit("devtools", { open: true });
      if (guest.debugger.isAttached()) guest.debugger.detach();
    });
    guest.on("devtools-closed", () => {
      if (!this.#inspecting) return;
      this.#inspecting = false;
      void this.#restoreDebugger(++this.#toolsRevision);
    });
    const shortcut = (press: object) => {
      if (!this.#closed) emit("shortcut", { ...press });
    };
    this.#shortcuts = new GuestShortcuts(guest, shortcut);
    this.#input = new GuestInput(guest, {
      locked: () =>
        this.#closed ||
        this.#agentActive ||
        (this.#draining && !this.#awaitingFence && !this.#humanActive),
      blocked: press => this.#draining || (press && this.#humanInput()),
      keymap: () => keymap?.(),
      shortcut,
      delivered: ({ typed, press, offered }) => {
        this.#activity?.input(this.#epoch, typed);
        if (press) gestures?.operatorPressed(press.foreground);
        // Later input of the operator ends the wait for an earlier key.
        if (offered) this.#shortcuts.expect(offered);
        else this.#shortcuts.cancel();
      },
    });
    guest.ipc.on("browser:paste", () => {
      if (!this.#closed) this.#activity?.input(this.#epoch, true);
    });
    guest.on("did-navigate", () => {
      if (this.#closed || this.#zoom === undefined) return;
      guest.setZoomFactor(this.#zoom);
      this.#reportSize();
    });
    guest.on("did-start-navigation", event => {
      if (event.isMainFrame && !event.isSameDocument) this.#navigating = event.url;
    });
    guest.on("did-redirect-navigation", event => {
      if (event.isMainFrame) this.#navigating = event.url;
    });
    guest.on("did-finish-load", () => {
      this.#navigating = undefined;
    });
    guest.on("did-fail-load", (_e, code, _text, url, main) => {
      if (
        main &&
        code !== -3 &&
        !this.#closed &&
        (this.#navigating === "" || url === this.#navigating)
      )
        emit("load_failed", { url, code });
    });
  }

  async #restoreDebugger(revision: number) {
    if (this.#closed) return;
    const debug = this.#guest.debugger;
    try {
      if (!debug.isAttached()) debug.attach("1.3");
      await debug.sendCommand("Page.enable", {});
      if (this.#closed || revision !== this.#toolsRevision) return;
      // The daemon resets the page context on navigation. Runtime.enable then
      // reports the isolated worlds that already exist in the current document.
      const { frameTree } = await debug.sendCommand("Page.getFrameTree");
      if (this.#closed || revision !== this.#toolsRevision) return;
      if (frameTree?.frame) {
        this.#record(frameTree.frame);
        this.#documentChanged(frameTree.frame.loaderId);
        this.#emit("cdp_event", {
          method: "Page.frameNavigated",
          params: { frame: frameTree.frame },
        });
      }
      for (const [method, params] of [
        ["Network.enable", networkMetadataOnly],
        ["Runtime.enable", {}],
        ["Runtime.addBinding", this.#pageBinding],
        ["Page.addScriptToEvaluateOnNewDocument", this.#pageScript],
        ["Page.setInterceptFileChooserDialog", { enabled: true }],
      ] as const) {
        if (!params) continue;
        await debug.sendCommand(method, params);
        if (this.#closed || revision !== this.#toolsRevision) return;
      }
      this.#devTools = false;
      this.#emit("devtools", { open: false });
      this.#reportSize();
    } catch {
      if (!this.#closed && revision === this.#toolsRevision) this.#emit("devtools", { open: true });
    }
  }

  #reportSize() {
    if (this.#closed || this.#devTools || !this.#nativeFill) return;
    if (this.#reporting) {
      this.#resized = true;
      return;
    }
    this.#reporting = true;
    void this.#guest.debugger
      .sendCommand("Page.getLayoutMetrics")
      .then(({ cssLayoutViewport }) => {
        if (!cssLayoutViewport || this.#closed || !this.#nativeFill) return;
        const { clientWidth: width, clientHeight: height } = cssLayoutViewport;
        if (
          !Number.isSafeInteger(width) ||
          !Number.isSafeInteger(height) ||
          width < 100 ||
          height < 100
        )
          return;
        const key = width + "x" + height;
        if (this.#size === key) return;
        this.#size = key;
        this.#emit("viewer_size", { width, height });
      })
      .catch(() => {
        this.#size = "";
      })
      .finally(() => {
        this.#reporting = false;
        if (this.#resized) {
          this.#resized = false;
          this.#reportSize();
        }
      });
  }

  async setDisplay(fill: boolean, zoom: number) {
    if (this.#closed) return;
    // The daemon can receive the initial resize before it creates the viewport.
    // The first display update comes from the ready tab and confirms its size.
    if (this.#zoom === undefined) this.#size = "";
    if (this.#zoom !== zoom) {
      this.#guest.setZoomFactor(zoom);
      this.#zoom = zoom;
    }
    if (this.#nativeFill === fill) {
      this.#reportSize();
      return;
    }
    this.#nativeFill = fill;
    this.#size = "";
    if (this.#lastMetrics) await this.#metrics(this.#lastMetrics);
    else this.#reportSize();
  }

  async #metrics(params: Record<string, unknown>) {
    this.#lastMetrics = params;
    if (this.#nativeFill && !params.mobile) {
      const result = await this.#guest.debugger.sendCommand("Emulation.clearDeviceMetricsOverride");
      this.#reportSize();
      return result;
    }
    return this.#guest.debugger.sendCommand("Emulation.setDeviceMetricsOverride", {
      ...params,
      deviceScaleFactor: 0,
    });
  }

  #documentChanged(loader: string) {
    this.#activity?.documentChanged(loader);
    this.#gestures?.documentChanged(loader);
  }

  #record(frame: Frame) {
    const previous = this.#documents.get(frame.id);
    if (previous && previous.loader === frame.loaderId) return previous.generation;
    const generation = (previous?.generation ?? 0) + 1;
    this.#documents.set(frame.id, { loader: frame.loaderId, generation });
    return generation;
  }

  prepareUnload(request_id: string | undefined): void {
    if (!this.#closed) this.#activity?.answer(this.#epoch, request_id);
  }

  #humanInput(): boolean {
    if (this.#humanActive) return false;
    // The daemon can grant an agent control before the guest receives the turn.
    // Hold this press until the daemon confirms a human writer.
    this.#awaitingFence = true;
    this.#draining = true;
    this.#emit("human_input", { epoch: this.#epoch + 1, desktop_input_seq: ++this.#inputSeq });
    return true;
  }

  rejectInput(sequence: number | undefined): void {
    if (this.#closed || !this.#awaitingFence || sequence !== this.#inputSeq) return;
    this.#input.discard();
    this.#humanActive = false;
    this.#awaitingFence = false;
    this.#draining = false;
  }

  setAgentActive(active: boolean, human = false): void {
    this.#agentActive = active;
    this.#humanActive = human && !active;
    if (active) this.#shortcuts.cancel();
    if (active && this.#awaitingFence) {
      this.#awaitingFence = false;
      this.#draining = false;
    }
    if (!this.#humanActive && !this.#awaitingFence) this.#input.discard();
  }

  async drain(epoch: number, writer: { active?: boolean; human?: boolean } = {}): Promise<void> {
    if (this.#closed || !Number.isSafeInteger(epoch) || epoch <= this.#epoch) return;
    if (this.#draining && (!this.#awaitingFence || epoch !== this.#epoch + 1)) return;
    this.#awaitingFence = false;
    this.#draining = true;
    this.#epoch = epoch;
    this.setAgentActive(writer.active === true, writer.human === true);
    await Promise.allSettled(this.#pending);
    if (this.#closed) return;
    try {
      for (const key of this.#keys.values()) {
        await this.#guest.debugger.sendCommand("Input.dispatchKeyEvent", {
          ...key,
          type: "keyUp",
          modifiers: 0,
        });
      }
      for (const mouse of this.#buttons.values()) {
        await this.#guest.debugger.sendCommand("Input.dispatchMouseEvent", {
          ...mouse,
          type: "mouseReleased",
          buttons: 0,
        });
      }
      if (this.#closed) return;
      this.#keys.clear();
      this.#buttons.clear();

      this.#emit("fence_drained", { epoch });
      this.#draining = false;
      if (this.#humanActive) this.#input.replay(this.#guest);
    } catch {
      this.#draining = true;
    }
  }

  #guard(command: Command): void {
    const method = command.method ?? "";
    const epoch = command.expected_epoch ?? 0;
    if (
      this.#closed ||
      this.#devTools ||
      this.#guest.isDevToolsOpened() ||
      !method ||
      method.startsWith("Fetch.") ||
      method.startsWith("Browser.") ||
      method === "Target.attachToBrowserTarget" ||
      !Number.isSafeInteger(epoch) ||
      (mutation.test(method) && !epoch) ||
      (epoch && (this.#draining || epoch < this.#epoch))
    ) {
      throw new Error("Browser command rejected.");
    }
  }

  async call(command: Command): Promise<void> {
    const request_id = command.request_id;
    try {
      this.#guard(command);
      if (command.expected_epoch) {
        this.#epoch = command.expected_epoch;
        if (this.#agentActive && mutation.test(command.method ?? "")) this.#gestures?.agentActed();
      }
      const pending = this.#execute(command);
      if (command.expected_epoch) this.#pending.add(pending);
      try {
        const result = await pending;
        this.#guard(command);
        this.#emit("cdp_reply", { request_id, result: result ?? {} });
      } finally {
        this.#pending.delete(pending);
      }
    } catch {
      // The relay cancels commands only after it accepts the fence. A rejected
      // press must not leave a command waiting for a reply.
      if (!this.#closed && (!this.#draining || this.#awaitingFence || !command.expected_epoch))
        this.#emit("cdp_reply", {
          request_id,
          error: this.#devTools ? "browser_devtools_open" : "Browser command failed.",
        });
    }
  }

  async #execute(command: Command): Promise<unknown> {
    const { method, params, cdp_session_id: session, binding } = command;
    const debug = this.#guest.debugger;
    if (binding) {
      if (
        method !== "Input.insertText" ||
        !binding.frame_id ||
        !binding.origin ||
        binding.backend_node_id <= 0
      ) {
        throw new Error("Invalid receiver.");
      }
      const result: { frameTree: FrameTree } = await debug.sendCommand(
        "Page.getFrameTree",
        {},
        session
      );
      const frame = findFrame(result.frameTree, binding.frame_id);
      if (
        !frame ||
        frame.securityOrigin !== binding.origin ||
        this.#record(frame) !== binding.document_gen
      ) {
        throw new Error("Document changed.");
      }
      const world = await debug.sendCommand(
        "Page.createIsolatedWorld",
        { frameId: frame.id, worldName: "compozy-focus" },
        session
      );
      const active = await debug.sendCommand(
        "Runtime.evaluate",
        {
          contextId: world.executionContextId,
          silent: true,
          expression:
            "(() => { let node = document.activeElement; while (node?.shadowRoot?.activeElement) node = node.shadowRoot.activeElement; return document.hasFocus() ? node : null })()",
        },
        session
      );
      const objectId = active.result?.objectId;
      if (!objectId) throw new Error("Focus changed.");
      try {
        const { node } = await debug.sendCommand("DOM.describeNode", { objectId }, session);
        this.#guard(command);
        if (
          node.backendNodeId !== binding.backend_node_id ||
          this.#documents.get(frame.id)?.generation !== binding.document_gen
        ) {
          throw new Error("Receiver changed.");
        }
        return await debug.sendCommand(method, params, session);
      } finally {
        await debug.sendCommand("Runtime.releaseObject", { objectId }, session);
      }
    }
    if (!method) throw new Error("Missing browser command.");
    if (!session && method === "Emulation.setDeviceMetricsOverride" && params)
      return this.#metrics(params);
    // The renderer can switch to Fill before the main frame acknowledges the clear.
    const clearMetrics = !session && method === "Emulation.clearDeviceMetricsOverride";
    if (clearMetrics) this.#lastMetrics = undefined;
    const result: unknown = await debug.sendCommand(method, params, session);
    // Replay only the daemon's isolated page observer after a debugger detach.
    if (
      !session &&
      method === "Runtime.addBinding" &&
      params?.executionContextName === "compozy.page"
    )
      this.#pageBinding = params;
    if (
      !session &&
      method === "Page.addScriptToEvaluateOnNewDocument" &&
      params?.worldName === "compozy.page"
    )
      this.#pageScript = params;
    if (clearMetrics) {
      // Another client can set its own size for the page. The daemon needs the size of this guest.
      this.#size = "";
      this.#reportSize();
    }
    if (method === "Input.dispatchKeyEvent" && params) {
      const key = String(params.code ?? params.key);
      if (params.type === "keyUp") this.#keys.delete(key);
      if (params.type === "keyDown" || params.type === "rawKeyDown") this.#keys.set(key, params);
    }
    if (method === "Input.dispatchMouseEvent" && params) {
      const key = String(params.button);
      if (params.type === "mouseReleased") this.#buttons.delete(key);
      if (params.type === "mousePressed") this.#buttons.set(key, params);
    }
    return result;
  }

  close(reason: "closed" | "crashed" | "disconnected" = "closed"): void {
    if (this.#closed) return;
    this.#closed = true;
    this.#activity?.close();
    this.#shortcuts.cancel();
    this.#emit("detached", { reason });
    if (!this.#guest.isDestroyed()) {
      if (this.#guest.debugger.isAttached()) this.#guest.debugger.detach();
      this.#guest.close();
    }
  }
}
