import type { WebContents } from "electron";

import type { Actor, GuestGestures } from "./guest-gestures";

const permissionLifetime = 30_000;
/** A page answers a navigation of CompozyOS in this time, or another navigation asks. */
const operationLifetime = 5_000;

/** Commands that replace the page of the main frame. */
export const rootNavigations = new Set([
  "Page.navigate",
  "Page.navigateToHistoryEntry",
  "Page.reload",
]);
const opening = "Page.javascriptDialogOpening";
const closed = "Page.javascriptDialogClosed";

type Params = Record<string, unknown>;
type Answer = (accept: boolean, text: string) => void;

interface Operation {
  /** Starts the same operation again. */
  again: () => void;
  at: number;
}

interface PageDialogsHost {
  gestures: GuestGestures;
  /** Who controls the page now. Only this actor can answer a dialog. */
  actor: () => Actor;
  /** The control epoch of the agent that has the page. The operator has zero in each epoch. */
  control: () => number;
  /** Reports a debugger event to the daemon. */
  report: (method: string, params: Params) => void;
}

/**
 * Makes CompozyOS the only owner of the dialogs of one page.
 *
 * For `alert`, `confirm` and `prompt`, the debugger reports the dialog and takes its answer, and
 * Chromium accepts one answer. Electron then shows no message box.
 *
 * A question before a page unloads needs its answer at once, so the first attempt always stays. The
 * app keeps the question open for the daemon. After **Leave**, it repeats an operation of CompozyOS
 * one time. For a navigation of the page, it permits one more attempt of the same actor.
 */
export class PageDialogs {
  readonly #guest: WebContents;
  readonly #host: PageDialogsHost;
  /** The answer of Electron to the open dialog. */
  #answer: Answer | undefined;
  #open = false;
  /** The question of the unload that Chromium asks now. */
  #asked: Params | undefined;
  /** The question that waits for the answer of the daemon. */
  #question: { operation: Operation | undefined } | undefined;
  #operation: Operation | undefined;
  #repeats = false;
  #permission: { actor: Actor; control: number; presses: number; until: number } | undefined;
  #document = "";

  constructor(guest: WebContents, host: PageDialogsHost) {
    this.#guest = guest;
    this.#host = host;
    this.#ownMessageBoxes();
    guest.on("will-prevent-unload", event => {
      if (this.#leaves()) event.preventDefault();
    });
    guest.on("did-start-navigation", event => {
      if (event.isMainFrame) this.#started();
    });
  }

  // Electron emits this internal event for each dialog, and it has a listener that shows a box.
  #ownMessageBoxes() {
    const events: NodeJS.EventEmitter = this.#guest;
    const shown = events.listeners("-run-dialog");
    events.removeAllListeners("-run-dialog");
    events.on("-run-dialog", (info: unknown, answer: Answer) => {
      if (this.#open) {
        this.#answer = answer;
        return;
      }
      // Without the debugger, for example during DevTools, the daemon does not know the dialog.
      for (const show of shown) Reflect.apply(show, this.#guest, [info, answer]);
    });
  }

  /** Reads an event of the main session. An event that it takes does not go to the daemon. */
  takes(method: string, params: Params): boolean {
    if (method === opening) {
      if (params.type === "beforeunload") {
        this.#asked = params;
        return true;
      }
      // A script can continue after the page stayed, and the daemon knows one dialog.
      this.#settle(false);
      this.#open = true;
    }
    if (method === closed) {
      if (this.#asked) {
        this.#asked = undefined;
        return true;
      }
      this.#open = false;
      this.#answer = undefined;
    }
    return false;
  }

  /** Records an operation of CompozyOS that can make the page unload. */
  started(method: string, again: () => void): void {
    if (rootNavigations.has(method)) this.#operation = { again, at: Date.now() };
  }

  /** Answers the open question, or gives nothing if the dialog belongs to the debugger. */
  answer(accept: boolean): { leave?: "continued" | "repeat_action" } | undefined {
    const question = this.#question;
    if (!question) return undefined;
    this.#settle(accept);
    if (!accept) return {};
    if (question.operation) {
      this.#repeats = true;
      question.operation.again();
      return { leave: "continued" };
    }
    const actor = this.#host.actor();
    this.#permission = {
      actor,
      control: this.#host.control(),
      presses: this.#host.gestures.presses(actor),
      until: Date.now() + permissionLifetime,
    };
    return { leave: "repeat_action" };
  }

  documentChanged(loader: string): void {
    if (loader === this.#document) return;
    this.#document = loader;
    this.#settle(false);
    this.#permission = undefined;
    this.#started();
  }

  /** Cancels each open dialog. The daemon then has no way to answer it. */
  cancel(): void {
    this.#settle(false);
    this.#asked = undefined;
    this.#open = false;
    const answer = this.#answer;
    this.#answer = undefined;
    answer?.(false, "");
  }

  #started() {
    this.#operation = undefined;
    this.#repeats = false;
  }

  #settle(result: boolean) {
    if (!this.#question) return;
    this.#question = undefined;
    this.#host.report(closed, { result, userInput: "" });
  }

  /** Whether the page can leave now. If it cannot, the operator or the agent gets the question. */
  #leaves(): boolean {
    if (this.#repeats) {
      this.#repeats = false;
      return true;
    }
    const permission = this.#permission;
    if (
      permission &&
      Date.now() < permission.until &&
      this.#host.control() === permission.control &&
      this.#host.gestures.presses(permission.actor) > permission.presses
    ) {
      this.#permission = undefined;
      return true;
    }
    const operation = this.#operation;
    this.#operation = undefined;
    if (this.#question || !this.#asked) return false;
    const recent = operation && Date.now() - operation.at < operationLifetime;
    this.#question = { operation: recent ? operation : undefined };
    this.#host.report(opening, this.#asked);
    return false;
  }
}
