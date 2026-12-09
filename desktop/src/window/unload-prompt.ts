import type { MessageBoxSyncOptions } from "electron";

const LEAVE = 0;
const STAY = 1;

/**
 * The native prompt for a page that blocks its unload. A dirty agent editor or a retained draft
 * cancels `beforeunload`, and Electron then closes or reloads nothing without a word (#1546).
 * Stay is the default and the cancel answer, so Escape or a dismissed sheet keeps the edits.
 */
export const UNLOAD_PROMPT: MessageBoxSyncOptions = {
  type: "warning",
  title: "CompozyOS",
  message: "Leave with unsaved changes?",
  detail: "Your edits are not saved. They are lost if you leave.",
  buttons: ["Leave", "Stay"],
  defaultId: STAY,
  cancelId: STAY,
  noLink: true,
};

/**
 * Answers Electron's `will-prevent-unload`: the unload continues only when the operator picks
 * Leave. Preventing the event is how Electron ignores the page's `beforeunload` veto. Returns
 * whether the operator chose to leave.
 */
export function resolveBlockedUnload(
  event: { preventDefault(): void },
  ask: (options: MessageBoxSyncOptions) => number
): boolean {
  if (ask(UNLOAD_PROMPT) !== LEAVE) return false;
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
