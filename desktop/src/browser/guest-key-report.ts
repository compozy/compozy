import type { IpcRenderer } from "electron";

function formatsText(event: KeyboardEvent): boolean {
  const primary = event.ctrlKey !== event.metaKey && !event.altKey && !event.shiftKey;
  if (!primary || !["KeyB", "KeyI", "KeyU"].includes(event.code)) return false;
  // Native rich-text formatting does not call preventDefault.
  const target = event.composedPath()[0];
  return (
    target instanceof HTMLElement &&
    target.isContentEditable &&
    !(target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement)
  );
}

/**
 * Tells the app that the operator pasted. The page menu and the Edit menu of the system paste
 * without a key, and a page can cancel the event and insert the text itself.
 */
export function reportPaste(ipc: Pick<IpcRenderer, "send">): void {
  window.addEventListener(
    "paste",
    event => {
      if (event.isTrusted) ipc.send("browser:paste");
    },
    { capture: true }
  );
}

/**
 * Tells the app whether the page used a key with a modifier. It runs in the isolated world of each
 * frame, before the page's own listeners exist.
 */
export function reportPageKeys(ipc: Pick<IpcRenderer, "send">): void {
  window.addEventListener(
    "keydown",
    event => {
      if (!event.isTrusted || event.repeat || event.isComposing) return;
      if (!event.altKey && !event.ctrlKey && !event.metaKey) return;
      const formatting = formatsText(event);
      const address = location.href;
      // The page can prevent the default in any later listener. Read the answer after the last one.
      setTimeout(() => {
        // A key that changed the address did something in the page.
        const used = event.defaultPrevented || formatting || location.href !== address;
        ipc.send("browser:key-report", {
          code: event.code,
          alt: event.altKey,
          control: event.ctrlKey,
          meta: event.metaKey,
          shift: event.shiftKey,
          used,
        });
      });
    },
    { capture: true }
  );
}
