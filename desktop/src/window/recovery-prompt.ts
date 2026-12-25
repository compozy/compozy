import { getLocale } from "@compozy/i18n";
import * as boot from "@compozy/i18n/messages/desktop_boot";
import * as m from "@compozy/i18n/messages/desktop_menu";
import type { BrowserWindow, Dialog, MessageBoxOptions } from "electron";

const REOPEN = 0;
const OPEN_LOGS = 1;
const QUIT = 2;

const WAIT = 0;
const RELOAD = 1;

/** Why the window has no page: its renderer keeps crashing, or the page did not load. */
export type ReopenCause = "crash" | "load";

/** The question for a window without a page. Escape reopens it, so a stray key never quits. */
function reopenPrompt(cause: ReopenCause): MessageBoxOptions {
  const locale = getLocale();
  return {
    type: "error",
    title: "CompozyOS",
    message:
      cause === "crash"
        ? m.desktop_menu_crash({}, { locale })
        : boot.desktop_boot_window_load_failed({}, { locale }),
    detail: m.desktop_menu_crash_detail({}, { locale }),
    buttons: [
      m.desktop_menu_reopen({}, { locale }),
      boot.desktop_boot_logs({}, { locale }),
      m.desktop_menu_quit({ app: "CompozyOS" }, { locale }),
    ],
    defaultId: REOPEN,
    cancelId: REOPEN,
    noLink: true,
  };
}

/** The question for a page that does not answer. Escape waits, because a reload loses text. */
function reloadPrompt(): MessageBoxOptions {
  const locale = getLocale();
  return {
    type: "warning",
    title: "CompozyOS",
    message: m.desktop_menu_unresponsive({}, { locale }),
    detail: m.desktop_menu_unresponsive_detail({}, { locale }),
    buttons: [m.desktop_menu_wait({}, { locale }), m.desktop_menu_reload({}, { locale })],
    defaultId: WAIT,
    cancelId: WAIT,
    noLink: true,
  };
}

/** Shows the native message box. A desktop E2E observer answers it instead of the operator. */
async function show(
  window: BrowserWindow,
  dialog: Dialog,
  options: MessageBoxOptions
): Promise<number> {
  const observer = Reflect.get(globalThis, "__compozyRecoveryPromptObserver");
  if (process.env.COMPOZY_DESKTOP_E2E === "1" && typeof observer === "function") {
    return Number(await observer(options));
  }
  return (await dialog.showMessageBox(window, options)).response;
}

/**
 * Asks the operator how to continue when the page of the product window crashed, did not load or
 * does not answer. At most one prompt is open, and a page that comes back dismisses it.
 */
export class RecoveryPrompt {
  readonly #dialog: Dialog;
  readonly #openLogs: () => Promise<unknown>;
  #prompt: AbortController | null = null;

  constructor(dialog: Dialog, openLogs: () => Promise<unknown>) {
    this.#dialog = dialog;
    this.#openLogs = openLogs;
  }

  /** Resolves with the answer, or `null` when the prompt was dismissed. Open logs asks again. */
  async askReopen(window: BrowserWindow, cause: ReopenCause): Promise<"reopen" | "quit" | null> {
    this.dismiss();
    const prompt = new AbortController();
    this.#prompt = prompt;
    try {
      for (;;) {
        const answer = await this.#ask(window, prompt.signal, reopenPrompt(cause));
        if (answer === REOPEN) return "reopen";
        if (answer === QUIT) return "quit";
        if (answer !== OPEN_LOGS) return null;
        await this.#openLogs();
        if (prompt.signal.aborted) return null;
      }
    } finally {
      if (this.#prompt === prompt) this.#prompt = null;
    }
  }

  /** Resolves `true` when the operator reloads a page that does not answer. */
  async askReload(window: BrowserWindow): Promise<boolean> {
    if (this.#prompt) return false;
    const prompt = new AbortController();
    this.#prompt = prompt;
    try {
      return (await this.#ask(window, prompt.signal, reloadPrompt())) === RELOAD;
    } finally {
      if (this.#prompt === prompt) this.#prompt = null;
    }
  }

  dismiss(): void {
    this.#prompt?.abort();
    this.#prompt = null;
  }

  /** The answer, or `null` for a dismissed prompt: a closed message box reports its cancel button. */
  async #ask(
    window: BrowserWindow,
    prompt: AbortSignal,
    options: MessageBoxOptions
  ): Promise<number | null> {
    const box = new AbortController();
    const close = () => box.abort();
    prompt.addEventListener("abort", close, { once: true });
    try {
      const answer = await show(window, this.#dialog, { ...options, signal: box.signal });
      return prompt.aborted ? null : answer;
    } finally {
      prompt.removeEventListener("abort", close);
    }
  }
}
