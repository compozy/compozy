import { createContext } from "react";

/** A chord of the shell's effective keymap, as a Browser window sees it. */
export interface BrowserShellKey {
  /**
   * - `reserved` — a tab, window or desktop command. The shell takes it before the page.
   * - `back` — the shell's Back, which is the Back of the page in a Browser.
   * - `page-first` — every other command. It runs only when the page does not use the chord.
   */
  kind: "reserved" | "back" | "page-first";
  run: () => void;
}

export interface BrowserShell {
  /** The shell command of a key event. Editing keys and keys without a command have none. */
  match: (event: KeyboardEvent) => BrowserShellKey | undefined;
  /** Goes up each time the operator asks for a new page. Start then focuses its address. */
  startRequests: number;
}

/** What the shell gives to the Browser in one of its windows. */
export const BrowserShellContext = createContext<BrowserShell>({
  match: () => undefined,
  startRequests: 0,
});

const REPORT_TIMEOUT_MS = 2000;
let lastShortcut = 0;

/**
 * The page-first chord that waits for the page. The daemon answers with the id of the key event, so
 * an old answer, or the answer to another client, runs nothing.
 */
export class BrowserPageFirstKeys {
  #supported = false;
  #pending:
    | { id: string; field: HTMLElement; run: () => void; expiry: ReturnType<typeof setTimeout> }
    | undefined;

  /** An older daemon sends no report, and the chord then belongs to the page only. */
  get supported() {
    return this.#supported;
  }

  setFeatures(features: readonly string[]) {
    this.#supported = features.includes("key_report");
  }

  /** Keeps the command until the report of this press. `field` holds the page's keyboard. */
  expect(field: HTMLElement, run: () => void): string {
    this.clear();
    const id = "k" + ++lastShortcut;
    this.#pending = { id, field, run, expiry: setTimeout(() => this.clear(), REPORT_TIMEOUT_MS) };
    return id;
  }

  report(id: string, used: boolean) {
    const pending = this.#pending;
    if (pending?.id !== id) return;
    this.clear();
    if (!used && pending.field.ownerDocument.activeElement === pending.field) pending.run();
  }

  clear() {
    clearTimeout(this.#pending?.expiry);
    this.#pending = undefined;
  }
}
