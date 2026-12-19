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

type Emit = (type: string, data?: Record<string, unknown>) => void;

interface Frame {
  id: string;
  securityOrigin: string;
  loaderId: string;
}

interface FrameTree {
  frame: Frame;
  childFrames?: FrameTree[];
}

function findFrame(tree: FrameTree, id: string): Frame | undefined {
  if (tree.frame.id === id) return tree.frame;
  for (const child of tree.childFrames ?? []) {
    const match = findFrame(child, id);
    if (match) return match;
  }
  return undefined;
}

export class GuestDriver {
  readonly #guest: WebContents;
  readonly #emit: Emit;
  readonly #pending = new Set<Promise<unknown>>();
  readonly #keys = new Map<string, Record<string, unknown>>();
  readonly #buttons = new Map<string, Record<string, unknown>>();
  readonly #documents = new Map<string, { loader: string; generation: number }>();
  #epoch = 1;
  #inputSeq = 0;
  #agentActive = false;
  #devTools = false;
  #draining = false;
  #closed = false;
  #deadline: ReturnType<typeof setTimeout> | undefined;

  constructor(guest: WebContents, emit: Emit) {
    this.#guest = guest;
    this.#emit = emit;
    guest.debugger.attach("1.3");
    guest.debugger.on("message", (_event, method, params, session) => {
      if (this.#closed) return;
      if (method === "Page.frameNavigated") this.#record(params.frame);
      this.#emit("cdp_event", { method, params, cdp_session_id: session });
    });
    guest.on("devtools-opened", () => {
      if (this.#closed || this.#devTools) return;
      this.#devTools = true;
      emit("devtools", { open: true });
      if (guest.debugger.isAttached()) guest.debugger.detach();
    });
    guest.on("devtools-closed", () => {
      if (this.#closed) return;
      try {
        if (!guest.debugger.isAttached()) guest.debugger.attach("1.3");
        this.#devTools = false;
        emit("devtools", { open: false });
      } catch {
        this.close();
      }
    });
    guest.on("before-input-event", (event, input) => {
      if (this.#draining || (input.type === "keyDown" && this.#humanInput()))
        event.preventDefault();
    });
    guest.on("before-mouse-event", (event, mouse) => {
      if (this.#draining || (mouse.type === "mouseDown" && this.#humanInput()))
        event.preventDefault();
    });
    guest.on("did-fail-load", (_e, _code, _text, url, main) => {
      if (main && !this.#closed) emit("load_failed", { url });
    });
  }

  #record(frame: Frame) {
    const previous = this.#documents.get(frame.id);
    if (previous && previous.loader === frame.loaderId) return previous.generation;
    const generation = (previous?.generation ?? 0) + 1;
    this.#documents.set(frame.id, { loader: frame.loaderId, generation });
    return generation;
  }

  #beginDrain(epoch: number) {
    this.#epoch = epoch;
    this.#draining = true;
    this.#deadline = setTimeout(() => this.close(), 250);
  }

  #humanInput(): boolean {
    if (this.#closed || this.#draining) return true;
    if (this.#inputSeq && !this.#agentActive) return false;
    this.#agentActive = false;
    this.#beginDrain(this.#epoch + 1);
    this.#emit("human_input", { epoch: this.#epoch, desktop_input_seq: ++this.#inputSeq });
    return true;
  }

  setAgentActive(active: boolean): void {
    if (active) this.#agentActive = true;
  }

  async drain(epoch: number): Promise<void> {
    if (this.#closed || !Number.isSafeInteger(epoch) || epoch < this.#epoch) return;
    if (!this.#draining) this.#beginDrain(epoch);
    if (epoch !== this.#epoch) return this.close();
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
      this.#agentActive = false;
      this.#keys.clear();
      this.#buttons.clear();
      clearTimeout(this.#deadline);
      this.#emit("fence_drained", { epoch });
      this.#draining = false;
    } catch {
      this.close();
    }
  }

  #guard(command: Command): void {
    const method = command.method ?? "";
    const epoch = command.expected_epoch ?? 0;
    const mutation =
      /^(Input\.|Page\.navigate|DOM\.(focus|setFileInputFiles)|Runtime\.evaluate)/u.test(method);
    if (
      this.#closed ||
      this.#devTools ||
      this.#guest.isDevToolsOpened() ||
      !method ||
      method.startsWith("Fetch.") ||
      method.startsWith("Browser.") ||
      method === "Target.attachToBrowserTarget" ||
      !Number.isSafeInteger(epoch) ||
      (mutation && !epoch) ||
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
        this.#agentActive = true;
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
      if (!this.#closed && (!this.#draining || !command.expected_epoch))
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
    const result: unknown = await debug.sendCommand(method, params, session);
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

  close(): void {
    if (this.#closed) return;
    this.#closed = true;
    clearTimeout(this.#deadline);
    this.#emit("detached");
    if (!this.#guest.isDestroyed()) {
      if (this.#guest.debugger.isAttached()) this.#guest.debugger.detach();
      this.#guest.close();
    }
  }
}
