import { fillReceiver, type ReceiverBinding } from "./focused-fill";
import type { Frame } from "./frame-tree";
import { GuestActivity } from "./guest-activity";
import { GuestDevTools } from "./guest-devtools";
import { GuestDisplay } from "./guest-display";
import { GuestFence } from "./guest-fence";
import type { GuestGestures } from "./guest-gestures";
import type { BrowserChord } from "./browser-keymap";
import { GuestInput } from "./guest-input";
import { GuestShortcuts } from "./guest-shortcuts";
import type { InputLease } from "./input-lease";
import { sendLeased, sendRelease } from "./leased-input";
import type { ModifierKey } from "./modifier-keys";
import { PageDialogs, rootNavigations } from "./page-dialogs";
import { PageReload } from "./page-reload";
import { type PagePosition, PageRestore } from "./page-restore";
import type { PageSize } from "./window-moves";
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
  binding?: ReceiverBinding;
}

export interface GuestOptions {
  /** Set when the daemon understands `input_activity`. */
  reportsInput?: boolean;
  /** The keys that the web shell uses now. */
  keymap?: () => readonly BrowserChord[] | undefined;
  modifiers?: () => ModifierKey[];
  gestures?: GuestGestures;
  /** Set when the daemon asks for the keyboard before an agent action. */
  lease?: (() => InputLease | undefined) | undefined;
  /** Set when the daemon shows the dialogs of the page. It needs `gestures`. */
  ownsDialogs?: boolean;
}

const mutation = /^(Input\.|Page\.navigate|DOM\.(focus|setFileInputFiles)|Runtime\.evaluate)/u;

/**
 * Chromium starts a navigation at once, but it replies only after the server answers. A sign-in
 * delays that answer until the operator has control, so the fence cannot wait for the reply.
 */
const waitsForServer = ({ method }: Command) => method === "Page.navigate";

const blankPage = "about:blank";

/** Commands that need no document: Stop, a new address, and the cookies of the profile. */
const duringRestore = new Set([
  "Page.stopLoading",
  "Network.getAllCookies",
  "Network.setCookies",
  "Network.deleteCookies",
  ...rootNavigations,
]);

/**
 * The answer to a refused command. While a page commits, Chromium refuses some commands of the main
 * frame, and the daemon can send them again. No other text of Chromium leaves the app.
 */
function refusal(error: unknown): string {
  return error instanceof Error && error.message === "Not attached to an active page"
    ? "browser_page_inactive"
    : "Browser command failed.";
}

const presses = new Set<unknown>(["mousePressed", "keyDown", "rawKeyDown"]);

type Emit = (type: string, data?: Record<string, unknown>) => void;

export class GuestDriver {
  readonly #guest: WebContents;
  readonly #emit: Emit;
  readonly #fence: GuestFence;
  readonly #documents = new Map<string, { loader: string; generation: number }>();
  #epoch = 1;
  #inputSeq = 0;
  #agentActive = false;
  #draining = false;
  #awaitingFence = false;
  #closed = false;
  readonly #input: GuestInput;
  readonly #activity: GuestActivity | undefined;
  readonly #gestures: GuestGestures | undefined;
  readonly #shortcuts: GuestShortcuts;
  readonly #lease: GuestOptions["lease"];
  readonly #dialogs: PageDialogs | undefined;
  readonly #tools: GuestDevTools;
  readonly #reload: PageReload;
  #navigating: string | undefined = "";
  #humanActive = false;
  readonly #display: GuestDisplay;
  readonly #restore: PageRestore;
  /** The operator closes the page, and the page did not ask to stay. */
  #leaving = false;

  constructor(
    guest: WebContents,
    emit: Emit,
    { reportsInput, keymap, modifiers, gestures, lease, ownsDialogs }: GuestOptions = {}
  ) {
    this.#lease = lease;
    this.#gestures = gestures;
    this.#guest = guest;
    this.#emit = emit;
    this.#reload = new PageReload(guest);
    this.#restore = new PageRestore(guest);
    if (reportsInput) this.#activity = new GuestActivity(emit);
    this.#fence = new GuestFence((method, params) =>
      this.#input.command(params, () => {
        const send = () => guest.debugger.sendCommand(method, params);
        return lease ? sendRelease(guest, { params, releaseKey: this.#releaseKey }, send) : send();
      })
    );
    if (ownsDialogs && gestures)
      this.#dialogs = new PageDialogs(guest, {
        gestures,
        actor: () => (this.#agentActive ? "agent" : "operator"),
        control: () => (this.#agentActive ? this.#epoch : 0),
        report: (method, params) => {
          this.#leaving = false;
          if (!this.#closed) emit("cdp_event", { method, params });
        },
      });
    this.#display = new GuestDisplay(guest, {
      closed: () => this.#closed,
      devTools: () => this.#tools.open,
      report: size => emit("viewer_size", size),
    });
    guest.debugger.attach("1.3");
    guest.debugger.on("message", (_event, method, params, session) => {
      if (this.#closed) return;
      if (!session && this.#restore.hides(method)) return;
      if (!session) this.#reload.observe(method, params);
      if (!session && method === "Page.frameResized") {
        this.#display.report();
        return;
      }
      if (!session && this.#dialogs?.takes(method, params)) return;
      if (!session && this.#leaving && this.#left(method, params)) return;
      if (method === "Page.frameNavigated") {
        this.#record(params.frame);
        if (!session && !params.frame.parentId) this.#documentChanged(params.frame.loaderId);
      }
      if (method === "Page.javascriptDialogOpening") this.#fence.dialogOpened();
      if (method === "Page.javascriptDialogClosed") this.#fence.dialogClosed();
      this.#emit("cdp_event", { method, params, cdp_session_id: session });
    });
    this.#tools = new GuestDevTools(guest, {
      closed: () => this.#closed,
      emit,
      opening: () => this.#dialogs?.cancel(),
      // Chromium closes the page dialog when the debugger detaches, and it reports no event.
      detached: () => this.#fence.dialogClosed(),
      document: frame => {
        this.#record(frame);
        this.#documentChanged(frame.loaderId);
        emit("cdp_event", { method: "Page.frameNavigated", params: { frame } });
      },
      display: this.#display,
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
      modifiers: () => modifiers?.() ?? [],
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

  /** The daemon reads the page next, so its commands wait for the document. */
  restore(position: PagePosition): void {
    if (!this.#closed) this.#restore.start(position);
  }

  /** Gives the debugger back to the daemon, which saves the sign-ins before it closes the page. */
  async closeDevTools(): Promise<void> {
    if (!this.#closed) await this.#tools.end();
  }

  /**
   * Closes the page as the operator does, so the page can ask first. `close` of Electron never asks
   * in a webview, but a navigation does. An empty page then replaces the page before the close.
   */
  async closePage(): Promise<void> {
    const debug = this.#guest.debugger;
    // The debugger reports the question. Without it, nobody could answer. The daemon closes the page
    // itself if the debugger takes too long.
    if (this.#dialogs && this.#tools.open) await this.#tools.end();
    if (this.#closed) return;
    if (!this.#dialogs || this.#tools.open || !debug.isAttached()) return this.close();
    const leave = () => {
      this.#leaving = true;
      void debug.sendCommand("Page.navigate", { url: blankPage }).catch(() => undefined);
    };
    this.#dialogs.started("Page.navigate", leave);
    leave();
  }

  /** Tells if an event belongs to the empty page of a close. The daemon does not see that page. */
  #left(method: string, params: Record<string, unknown>): boolean {
    if (method.startsWith("Page.frameStarted")) return true;
    const frame = method === "Page.frameNavigated" ? (params.frame as Frame) : undefined;
    if (frame?.url !== blankPage || frame.parentId) return false;
    this.close();
    return true;
  }

  setDisplay(fill: boolean, zoom: number) {
    return this.#display.set(fill, zoom);
  }

  keepZoom() {
    this.#display.keepZoom();
  }

  holdSize(size: PageSize) {
    this.#display.hold(size);
  }

  freeSize() {
    this.#display.free();
  }

  #documentChanged(loader: string) {
    this.#activity?.documentChanged(loader);
    this.#gestures?.documentChanged(loader);
    this.#dialogs?.documentChanged(loader);
    this.#reload.documentChanged(loader);
  }

  #record(frame: Frame) {
    const previous = this.#documents.get(frame.id);
    if (previous && previous.loader === frame.loaderId) return previous.generation;
    const generation = (previous?.generation ?? 0) + 1;
    this.#documents.set(frame.id, { loader: frame.loaderId, generation });
    return generation;
  }

  readonly #releaseKey = (key: unknown) => this.#input.releaseKey(this.#guest, key);

  /** Ends each press of the agent before the page loses the keyboard. */
  interruptInput(): void {
    if (!this.#closed) this.#fence.interrupt();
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
    await this.#fence.settle();
    if (this.#closed) return;
    try {
      await this.#fence.release();
      if (this.#closed) return;
      this.#emit("fence_drained", { epoch });
      this.#draining = false;
      if (this.#humanActive) this.#input.replay(this.#guest, this.#fence);
    } catch {
      this.#draining = true;
    }
  }

  #guard(command: Command): void {
    const method = command.method ?? "";
    const epoch = command.expected_epoch ?? 0;
    if (
      this.#closed ||
      this.#tools.open ||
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
      const waits = command.cdp_session_id || !duringRestore.has(command.method ?? "");
      if (this.#restore.ready && waits) await this.#restore.ready;
      this.#guard(command);
      if (command.expected_epoch) {
        // The daemon can send a command before it knows about the dialog.
        if (this.#fence.blocks(command.method ?? "")) throw new Error("A page dialog is open.");
        this.#epoch = command.expected_epoch;
        if (this.#agentActive && mutation.test(command.method ?? ""))
          this.#gestures?.agentActed(presses.has(command.params?.type));
      }
      const pending = this.#execute(command);
      if (command.expected_epoch && !waitsForServer(command)) this.#fence.add(pending);
      try {
        const result = await pending;
        this.#guard(command);
        this.#emit("cdp_reply", { request_id, result: result ?? {} });
      } finally {
        this.#fence.delete(pending);
      }
    } catch (error) {
      // The relay cancels commands only after it accepts the fence. A rejected
      // press must not leave a command waiting for a reply.
      if (!this.#closed && (!this.#draining || this.#awaitingFence || !command.expected_epoch))
        this.#emit("cdp_reply", {
          request_id,
          error: this.#tools.open ? "browser_devtools_open" : refusal(error),
        });
    }
  }

  async #execute(command: Command): Promise<unknown> {
    const { method, params, cdp_session_id: session, binding } = command;
    const debug = this.#guest.debugger;
    if (binding)
      return fillReceiver(debug, method, session, binding, {
        generation: frame => this.#record(frame),
        current: frameId => this.#documents.get(frameId)?.generation,
        guard: () => this.#guard(command),
        send: () => this.#send("Input.insertText", params, session),
      });
    if (!method) throw new Error("Missing browser command.");
    // CDP can wait indefinitely for a background webview to paint. The app keeps the guest
    // drawing while an agent uses it, so capturePage reads the current frame. A capture without
    // stayHidden marks the guest as visible, and a hidden page then draws at full rate after the
    // agent leaves it. Leave CDP clips and formats intact.
    if (
      this.#agentActive &&
      !session &&
      method === "Page.captureScreenshot" &&
      params?.format === "png" &&
      params.fromSurface === true &&
      Object.keys(params).length === 2
    ) {
      const image = await this.#guest.capturePage(undefined, { stayHidden: true });
      if (image.isEmpty()) throw new Error("The browser returned an empty image.");
      return { data: image.toPNG().toString("base64") };
    }
    if (!session && method === "Emulation.setDeviceMetricsOverride" && params)
      return this.#display.setMetrics(params);
    if (method === "Page.handleJavaScriptDialog") {
      const answer = this.#dialogs?.answer(params?.accept === true);
      if (answer) return answer;
    }
    // The app can end a press before the daemon does, for example when a page dialog closes.
    if (params && this.#fence.ended(method, params)) return {};
    const send = (): Promise<unknown> => {
      if (session || method !== "Page.reload") return this.#send(method, params, session);
      this.#reload.start(params);
      return Promise.resolve({});
    };
    if (!session) this.#dialogs?.started(method, () => void send().catch(() => undefined));
    if (!session && method === "Emulation.clearDeviceMetricsOverride")
      return this.#display.clearMetrics(send);
    const result = await send();
    if (!session) this.#tools.remember(method, params);
    return result;
  }

  #send(method: string, params: Record<string, unknown> | undefined, session?: string) {
    const guest = this.#guest;
    const send = () => {
      if (params) this.#fence.record(method, params);
      return this.#input.command(params, () => guest.debugger.sendCommand(method, params, session));
    };
    if (!this.#lease || !this.#agentActive || !method.startsWith("Input.")) return send();
    const releaseKey = (key: unknown) => {
      if (params) this.#fence.record(method, params);
      this.#releaseKey(key);
    };
    return sendLeased(guest, { method, params, lease: this.#lease(), releaseKey }, send);
  }

  close(reason: "closed" | "crashed" | "disconnected" = "closed"): void {
    if (this.#closed) return;
    this.#closed = true;
    this.#activity?.close();
    this.#shortcuts.cancel();
    this.#dialogs?.cancel();
    this.#emit("detached", { reason });
    if (!this.#guest.isDestroyed()) {
      if (this.#guest.debugger.isAttached()) this.#guest.debugger.detach();
      this.#guest.close();
    }
  }
}
