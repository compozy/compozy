import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_menu";
import type { BrowserWindow, Dialog, MessageBoxOptions, MessageBoxSyncOptions } from "electron";
import type { CloseBehavior } from "../product/product-contract";
import { isPackageInstallRefusal } from "../update/electron-installer-policy";

/**
 * How long a requested close waits for the page to unload or to ask. A renderer that cannot run
 * its `beforeunload` must not block a quit, so the close then counts as answered.
 */
export const CLOSE_ANSWER_DEADLINE_MS = 2_000;

const LEAVE = 0;
const STAY = 1;

/**
 * The native prompt for a page that blocks its unload. A dirty agent editor or a retained draft
 * cancels `beforeunload`, and Electron then closes or reloads nothing without a word (#1546).
 * Stay is the default and the cancel answer, so Escape or a dismissed sheet keeps the edits.
 */
export function unloadPrompt(): MessageBoxSyncOptions {
  return {
    type: "warning",
    title: "CompozyOS",
    message: m.desktop_menu_leave_title({}, { locale: getLocale() }),
    detail: m.desktop_menu_leave_body({}, { locale: getLocale() }),
    buttons: [
      m.desktop_menu_leave({}, { locale: getLocale() }),
      m.desktop_menu_stay({}, { locale: getLocale() }),
    ],
    defaultId: STAY,
    cancelId: STAY,
    noLink: true,
  };
}

/**
 * Answers Electron's `will-prevent-unload`: the unload continues only when the operator picks
 * Leave. Preventing the event is how Electron ignores the page's `beforeunload` veto. Returns
 * whether the operator chose to leave.
 */
export function resolveBlockedUnload(
  event: { preventDefault(): void },
  ask: (options: MessageBoxSyncOptions) => number
): boolean {
  if (ask(unloadPrompt()) !== LEAVE) return false;
  event.preventDefault();
  return true;
}

/**
 * Serializes operator Quit requests. The product window asks about unsaved edits through the
 * prompt above, and Stay keeps the app and its windows open. With no window to ask, for example
 * once shutdown started, the quit goes on. A request while another is pending joins it, so one
 * Quit never shows two prompts. The returned promise settles when the request is answered.
 */
export function operatorQuit(
  product: () => { requestClose(): Promise<boolean> } | null,
  quit: () => Promise<void>,
  logger: { error(message: string, error: unknown): void }
): () => Promise<void> {
  let pending: Promise<void> | null = null;
  return () => {
    pending ??= (async () => {
      if ((await product()?.requestClose()) ?? true) await quit();
    })()
      .catch(error => logger.error("operator quit", error))
      .finally(() => {
        pending = null;
      });
    return pending;
  };
}

/** Only hide a window when the desktop can bring it back. Quit still uses the unload prompt. */
export async function closeToTray(
  behavior: CloseBehavior,
  available: boolean,
  window: Pick<BrowserWindow, "hide">,
  appName: string,
  ask: (options: MessageBoxOptions) => Promise<number | undefined>,
  quit: () => Promise<void>
) {
  if (!available || behavior === "quit") return quit();
  if (behavior === "ask") {
    const locale = getLocale();
    const choice = await ask({
      message: m.desktop_menu_tray_ask({}, { locale }),
      buttons: [
        m.desktop_menu_quit({ app: appName }, { locale }),
        m.desktop_menu_tray_keep({}, { locale }),
        m.desktop_menu_tray_cancel({}, { locale }),
      ],
      defaultId: 0,
      cancelId: 2,
    });
    if (choice === 0) return quit();
    if (choice !== 1) return;
  }
  window.hide();
}

/** Shows the native unload prompt. A desktop E2E observer answers it instead of the operator. */
export function askUnload(
  window: BrowserWindow,
  dialog: Dialog,
  options: MessageBoxSyncOptions
): number {
  const observer = Reflect.get(globalThis, "__compozyUnloadPromptObserver");
  if (process.env.COMPOZY_DESKTOP_E2E === "1" && typeof observer === "function") {
    return Number(observer(options));
  }
  return dialog.showMessageBoxSync(window, options);
}

export async function askUpdateUnload(window: BrowserWindow, dialog: Dialog): Promise<boolean> {
  const observer = Reflect.get(globalThis, "__compozyUnloadPromptObserver");
  const answer =
    process.env.COMPOZY_DESKTOP_E2E === "1" && typeof observer === "function"
      ? await observer(unloadPrompt())
      : (await dialog.showMessageBox(window, unloadPrompt())).response;
  return answer === LEAVE;
}

/** Own the final window close while the installer holds the update lease. */
export function updateRestart(
  product: () => { requestClose(reason: "update"): Promise<boolean> } | null,
  cleanup: () => Promise<void>,
  releaseLock: () => void
) {
  let ownsQuit = false;
  let accepted = false;
  return {
    ownsQuit: () => ownsQuit,
    async confirmRestart(): Promise<boolean> {
      // Even a clean page can emit window-all-closed before requestClose returns.
      ownsQuit = true;
      try {
        accepted = (await product()?.requestClose("update")) ?? true;
        return accepted;
      } finally {
        ownsQuit = accepted;
      }
    },
    async prepareForRestart(signal: AbortSignal): Promise<void> {
      signal.throwIfAborted();
      await cleanup();
      signal.throwIfAborted();
      releaseLock();
    },
    /** Reports whether a failed update should quit; a refused package install leaves the shell. */
    releaseAfterError(error?: unknown): boolean {
      if (!accepted) return false;
      ownsQuit = false;
      accepted = false;
      return !isPackageInstallRefusal(error);
    },
  };
}
