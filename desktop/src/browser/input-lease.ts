import type { WebContents } from "electron";

import { replayKey } from "./key-replay";

/** The operator types for this time after each key press. */
const typingPause = 2000;
const leaseLifetime = 5000;
/** The shell answers a focus move in some milliseconds. */
const moveLimit = 500;
const moveRetry = 250;

export type LeaseEnd = "operator_typing" | "cancelled";

export class LeaseRefused extends Error {
  readonly reason: LeaseEnd;

  constructor(reason: LeaseEnd) {
    super("The page did not get the keyboard.");
    this.reason = reason;
  }
}

/** One lease covers all commands of one agent action on one page. */
export interface InputLease {
  /** False after the operator started to type. Only releases can then pass. */
  readonly active: boolean;
  /** Tells if a key or a text can go to the page now. If it cannot, the lease ends. */
  holdsKeyboard(): boolean;
  release(): Promise<void>;
}

export interface LeasedPage {
  contents: WebContents;
  /** Gives the keyboard to the page, or back to the element of the shell that had it. */
  moveKeyboard: (toPage: boolean) => void;
  /** Ends each press that the agent holds in the page. */
  releaseInput: () => void;
}

/**
 * Chromium sends the keys of the window, and those of the debugger, to the frame that has the focus.
 * `isFocused()` does not tell it, because it is also true while a field of the shell has the focus.
 */
export function hasKeyboard(contents: WebContents): boolean {
  return !contents.isDestroyed() && Boolean(contents.focusedFrame);
}

const modifierNames = ["Alt", "AltGraph", "Control", "Meta", "Shift"];

function wait(ms: number): Promise<void> {
  return new Promise(resolve => setTimeout(resolve, ms));
}

async function until(test: () => boolean): Promise<void> {
  const limit = Date.now() + moveLimit;
  while (!test() && Date.now() < limit) await wait(2);
}

interface Loan {
  readonly page: LeasedPage;
  /** The shell, or another page, that gets the keys of the operator after the return. */
  readonly keyboard: WebContents;
  /** Keys that the operator pressed before the keyboard was back. */
  readonly held: Electron.Input[];
  active: boolean;
  /** Set after the grant. */
  lost: ((reason: LeaseEnd) => void) | undefined;
  returned: Promise<void> | undefined;
}

/**
 * Lends the keyboard of the window to one page at a time. The operator goes first: a lease waits
 * for a pause, and the first key of the operator ends it.
 */
export class InputLeases {
  readonly #product: WebContents;
  readonly #pages = new Map<number, LeasedPage>();
  /** The last key press in each web contents. */
  readonly #typed = new Map<number, number>();
  /** Ends the watch of each web contents that is open. */
  readonly #stops = new Set<() => void>();
  #queue: Promise<void> = Promise.resolve();
  #loan: Loan | undefined;

  constructor(product: WebContents) {
    this.#product = product;
    this.#watch(product);
  }

  add(page: LeasedPage): void {
    const { contents } = page;
    const { id } = contents;
    this.#pages.set(id, page);
    this.#watch(contents);
    contents.on("did-create-window", child => this.#watch(child.webContents));
    contents.once("destroyed", () => this.#pages.delete(id));
  }

  close(): void {
    for (const stop of this.#stops) stop();
  }

  async acquire(
    guestId: number,
    deadlineMs: number,
    signal: AbortSignal,
    lost: (reason: LeaseEnd) => void = () => {}
  ): Promise<InputLease> {
    const page = this.#pages.get(guestId);
    if (!page) throw new LeaseRefused("cancelled");
    const deadline = Date.now() + deadlineMs;
    const previous = this.#queue;
    const turn = Promise.withResolvers<void>();
    this.#queue = previous.then(() => turn.promise);
    const pause = (condition: Promise<void>) => this.#pause(condition, deadline, signal);
    try {
      await pause(previous);
      for (;;) {
        const quiet = this.#typingEnds(guestId) - Date.now();
        if (quiet > 0) {
          await pause(wait(quiet));
          continue;
        }
        const loan = this.#lend(page);
        const taken = await this.#take(loan);
        if (taken && loan.active && !signal.aborted && Date.now() < deadline)
          return this.#grant(loan, lost, signal, turn.resolve);
        loan.active = false;
        await this.#giveBack(loan);
        await pause(wait(moveRetry));
      }
    } catch (error) {
      turn.resolve();
      throw error;
    }
  }

  /** Waits for the condition, and refuses the lease at the deadline or at a cancellation. */
  async #pause(condition: Promise<void>, deadline: number, signal: AbortSignal): Promise<void> {
    const stopped = Promise.withResolvers<void>();
    const cancel = () => stopped.reject(new LeaseRefused("cancelled"));
    if (signal.aborted) cancel();
    signal.addEventListener("abort", cancel, { once: true });
    const timer = setTimeout(
      () => stopped.reject(new LeaseRefused("operator_typing")),
      Math.max(0, deadline - Date.now())
    );
    try {
      await Promise.race([stopped.promise, condition]);
    } finally {
      clearTimeout(timer);
      signal.removeEventListener("abort", cancel);
    }
  }

  #typingEnds(guestId: number): number {
    let last = 0;
    for (const [id, at] of this.#typed) if (id !== guestId) last = Math.max(last, at);
    return last + typingPause;
  }

  #lend(page: LeasedPage): Loan {
    const other = [...this.#pages.values()].find(
      ({ contents }) => contents !== page.contents && hasKeyboard(contents)
    );
    const loan: Loan = {
      page,
      keyboard: other?.contents ?? this.#product,
      held: [],
      active: true,
      lost: undefined,
      returned: undefined,
    };
    this.#loan = loan;
    return loan;
  }

  /**
   * The only place that decides how an agent gets the keyboard. Without the move, an agent could
   * type only in a page that already has the keyboard, and each other action would be refused.
   */
  async #take(loan: Loan): Promise<boolean> {
    const { contents, moveKeyboard } = loan.page;
    moveKeyboard(true);
    await until(() => hasKeyboard(contents) || !loan.active || contents.isDestroyed());
    return hasKeyboard(contents);
  }

  #grant(
    loan: Loan,
    lost: (reason: LeaseEnd) => void,
    signal: AbortSignal,
    finish: () => void
  ): InputLease {
    loan.lost = reason => {
      lost(reason);
      void this.#giveBack(loan).then(finish);
    };
    const timer = setTimeout(() => this.#interrupt(loan, "cancelled"), leaseLifetime);
    const release = async () => {
      clearTimeout(timer);
      signal.removeEventListener("abort", abort);
      // An action that ended early did not send the release of its last press.
      this.#stop(loan);
      await this.#giveBack(loan);
      finish();
    };
    const abort = () => void release();
    signal.addEventListener("abort", abort, { once: true });
    return {
      get active() {
        return loan.active;
      },
      holdsKeyboard: () => {
        // A click of the operator can also move the keyboard.
        if (loan.active && !hasKeyboard(loan.page.contents))
          this.#interrupt(loan, "operator_typing");
        return loan.active;
      },
      release,
    };
  }

  /** The page still has the keyboard now, so it gets the release of its keys. */
  #stop(loan: Loan): void {
    if (!loan.active) return;
    loan.active = false;
    loan.page.releaseInput();
  }

  #interrupt(loan: Loan, reason: LeaseEnd): void {
    if (!loan.active) return;
    this.#stop(loan);
    void this.#giveBack(loan);
    loan.lost?.(reason);
  }

  #giveBack(loan: Loan): Promise<void> {
    return (loan.returned ??= this.#return(loan));
  }

  async #return(loan: Loan): Promise<void> {
    loan.page.moveKeyboard(false);
    await until(() => !hasKeyboard(loan.page.contents));
    if (this.#loan === loan) this.#loan = undefined;
    for (const input of loan.held) {
      if (loan.keyboard.isDestroyed()) return;
      // The keyboard gives the release to the page that had the press, and Chromium drops it there.
      for (const event of [...replayKey(input), ...replayKey({ ...input, type: "keyUp" })])
        loan.keyboard.sendInputEvent(event);
    }
  }

  #watch(contents: WebContents): void {
    const { id } = contents;
    const pressed = (event: Electron.Event, input: Electron.Input) =>
      this.#pressed(contents, event, input);
    const stop = () => {
      this.#stops.delete(stop);
      this.#typed.delete(id);
      contents.removeListener("before-input-event", pressed);
      // The shell stays open when its relay connects again.
      contents.removeListener("destroyed", stop);
    };
    contents.on("before-input-event", pressed);
    contents.once("destroyed", stop);
    this.#stops.add(stop);
  }

  #pressed(contents: WebContents, event: Electron.Event, input: Electron.Input): void {
    const loan = this.#loan;
    const inPage = loan?.page.contents === contents;
    const press = input.type === "keyDown";
    if (press) this.#typed.set(inPage ? loan.keyboard.id : contents.id, Date.now());
    if (!loan) return;
    // The shell still gets its own keys until the first one that went to the page.
    if (!inPage && !loan.held.length) {
      if (press) this.#interrupt(loan, "operator_typing");
      return;
    }
    // A key that the app used does not go to a field.
    if (!inPage && event.defaultPrevented) return;
    event.preventDefault();
    if (!press) return;
    // The next key carries the modifier, and its release goes to the shell.
    if (!modifierNames.includes(input.key)) loan.held.push(input);
    this.#interrupt(loan, "operator_typing");
  }
}
