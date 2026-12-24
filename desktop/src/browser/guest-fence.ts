type Params = Record<string, unknown>;
interface HeldInput {
  method: string;
  /** The event that ends the press. */
  release: Params;
}

/** Commands that continue during a page dialog: its answer, Stop, the display metrics and input. */
const duringDialog =
  /^(Input\.|Page\.(handleJavaScriptDialog|stopLoading)$|Emulation\.(setDeviceMetricsOverride|clearDeviceMetricsOverride|setTouchEmulationEnabled)$)/u;

function pressKey(method: string, params: Params): string | undefined {
  if (method === "Input.dispatchKeyEvent") return "key:" + String(params.code ?? params.key);
  if (method === "Input.dispatchMouseEvent") return "button:" + String(params.button);
  return undefined;
}

/**
 * Settles the commands and the held input of one writer before the next writer starts.
 *
 * Chromium answers a command that opened a page dialog only after the dialog closes. Such a command
 * does not delay the fence, and its held input waits for the dialog to close.
 */
export class GuestFence {
  readonly #send: (method: string, params: Params) => Promise<unknown>;
  readonly #pending = new Set<Promise<unknown>>();
  /** Commands that were in flight when the dialog opened. */
  readonly #interrupted = new Set<Promise<unknown>>();
  readonly #held = new Map<string, HeldInput>();
  /** Input of an earlier writer that waits for the dialog to close. */
  readonly #late = new Map<string, HeldInput>();
  #dialog = false;
  #opened = Promise.withResolvers<void>();
  #idle: ReturnType<typeof Promise.withResolvers<void>> | undefined;

  constructor(send: (method: string, params: Params) => Promise<unknown>) {
    this.#send = send;
  }

  /** Tells if the open dialog prevents the start of a command. The daemon has the same rule. */
  blocks(method: string): boolean {
    return this.#dialog && !duringDialog.test(method);
  }

  add(command: Promise<unknown>): void {
    this.#pending.add(command);
  }

  delete(command: Promise<unknown>): void {
    this.#interrupted.delete(command);
    this.#pending.delete(command);
    this.#checkIdle();
  }

  /** Tells if a release has no press to end: the page got its release, or gets it after the dialog. */
  ended(method: string, params: Params): boolean {
    const key = pressKey(method, params);
    if (!key || (params.type !== "keyUp" && params.type !== "mouseReleased")) return false;
    return this.#dialog ? this.#late.has(key) : !this.#held.has(key);
  }

  /** Records input at its dispatch, because the reply to a press can wait for a dialog. */
  record(method: string, params: Params): void {
    const key = pressKey(method, params);
    if (!key) return;
    const { text: _text, commands: _commands, ...input } = params;
    if (method === "Input.dispatchKeyEvent") {
      const press = params.type === "keyDown" || params.type === "rawKeyDown";
      const release = { ...input, type: "keyUp", modifiers: 0 };
      this.#update(key, press, params.type === "keyUp", { method, release });
    }
    if (method === "Input.dispatchMouseEvent") {
      const release = { ...input, type: "mouseReleased", buttons: 0 };
      const { type } = params;
      this.#update(key, type === "mousePressed", type === "mouseReleased", { method, release });
    }
  }

  #update(key: string, press: boolean, release: boolean, input: HeldInput) {
    if (press) {
      // The new press replaces the earlier one, so only its own release can end it.
      this.#late.delete(key);
      this.#held.set(key, input);
    }
    // Chromium can acknowledge a release during a dialog without a delivery to the page.
    if (release && !this.#dialog) this.#held.delete(key);
  }

  dialogOpened(): void {
    if (this.#dialog) return;
    this.#dialog = true;
    for (const command of this.#pending) this.#interrupted.add(command);
    this.#pending.clear();
    this.#opened.resolve();
    this.#checkIdle();
  }

  dialogClosed(): void {
    if (!this.#dialog) return;
    this.#dialog = false;
    this.#opened = Promise.withResolvers<void>();
    // A script can continue after its alert. The next fence waits for it again.
    for (const command of this.#interrupted) this.#pending.add(command);
    this.#interrupted.clear();
    for (const [key, input] of this.#late) {
      this.#late.delete(key);
      this.#end(key, input);
    }
  }

  #end(key: string, input: HeldInput) {
    const release = this.#send(input.method, input.release).catch(() => {
      // The next fence tries again if the debugger detached.
      if (!this.#held.has(key)) this.#held.set(key, input);
    });
    // The next writer waits for the release too.
    this.add(release);
    void release.then(() => this.delete(release));
  }

  /** Ends each held press without a wait for the page, because the writer has no more time. */
  interrupt(): void {
    for (const [key, input] of this.#held) {
      this.#held.delete(key);
      if (this.#dialog) this.#late.set(key, input);
      else this.#end(key, input);
    }
  }

  /** A new writer must wait for the frame to receive the click of the operator. */
  replayMouse(params: Params): void {
    const command = this.#send("Input.dispatchMouseEvent", params);
    this.add(command);
    // A detached debugger can reject a click after dispatch. A retry could click twice.
    const finish = () => this.delete(command);
    void command.then(finish, finish);
  }

  /** Waits for each command that no dialog interrupts. */
  settle(): Promise<void> {
    if (!this.#pending.size) return Promise.resolve();
    this.#idle ??= Promise.withResolvers<void>();
    return this.#idle.promise;
  }

  /** Ends each held press now, or after the open dialog closes. */
  async release(): Promise<void> {
    for (const [key, input] of this.#held) {
      if (this.#dialog) {
        this.#held.delete(key);
        this.#late.set(key, input);
        continue;
      }
      // The release can open a dialog too.
      await Promise.race([this.#send(input.method, input.release), this.#opened.promise]);
      this.#held.delete(key);
    }
  }

  #checkIdle() {
    if (this.#pending.size) return;
    this.#idle?.resolve();
    this.#idle = undefined;
  }
}
