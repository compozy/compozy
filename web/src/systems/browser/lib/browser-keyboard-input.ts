import { primaryShortcutModifier } from "@/systems/os/lib/window-manager-shortcuts";
import type { BrowserPageFirstKeys, BrowserShell } from "./browser-shell-keys";
import type { BrowserWireInput } from "./browser-wire-client";

type KeyInput = Extract<BrowserWireInput, { type: "key" }>;
export type SendBrowserInput = (input: BrowserWireInput) => boolean;
/** The shell commands that have a key, and the one that waits for the page. */
export type ShellKeys = { match: BrowserShell["match"]; pageFirst: BrowserPageFirstKeys };

/** Keys of the Browser window, and the paste that the browser turns into text. */
const windowKeys = new Set(["v", "l", "f", "r", "+", "-", "0", "="]);

export function modifiers(e: Pick<MouseEvent, "altKey" | "ctrlKey" | "metaKey" | "shiftKey">) {
  return Number(e.altKey) + 2 * Number(e.ctrlKey) + 4 * Number(e.metaKey) + 8 * Number(e.shiftKey);
}

/** Names the editing shortcuts that the operator uses. The host can have another system. */
function keyPlatform(): KeyInput["platform"] {
  if (primaryShortcutModifier(navigator.platform) === "meta") return "mac";
  return /^win/i.test(navigator.platform) ? "windows" : "linux";
}

/** Sends the keys, the text and the paste of `proxy`. The result releases each held key. */
export function installKeyboard(
  proxy: HTMLTextAreaElement,
  send: SendBrowserInput,
  signal: AbortSignal,
  shell?: ShellKeys
) {
  const pressed = new Map<string, KeyInput>();
  const reset = () => {
    proxy.value = "\u200b";
    proxy.setSelectionRange(1, 1);
  };
  reset();
  let composing = false;
  let committed = "";
  const key = (event: KeyboardEvent) => {
    if (
      event.isComposing ||
      composing ||
      event.keyCode === 229 ||
      ["Process", "Dead"].includes(event.key)
    )
      return;
    const command = (event.ctrlKey || event.metaKey) && !event.getModifierState("AltGraph");
    const up = event.type === "keyup";
    const shortcut = up ? undefined : shell?.match(event);
    if (
      shortcut ? shortcut.kind !== "page-first" : command && windowKeys.has(event.key.toLowerCase())
    )
      return;
    if (event.shiftKey && event.key === "Escape") {
      proxy.blur();
      return;
    }
    const id = event.code || event.key;
    if (up && !pressed.has(id)) return;
    event.preventDefault();
    const asks = shell?.pageFirst.supported && shortcut && !event.repeat;
    const text =
      up || command || asks
        ? ""
        : event.key === "Enter"
          ? "\r"
          : Array.from(event.key).length === 1
            ? event.key
            : "";
    const input: KeyInput = {
      type: "key",
      action: up ? "keyUp" : text ? "keyDown" : "rawKeyDown",
      key: event.key,
      code: event.code,
      text,
      windowsVirtualKeyCode: event.keyCode,
      modifiers: modifiers(event),
      repeat: event.repeat,
      location: event.location,
      keypad: event.location === KeyboardEvent.DOM_KEY_LOCATION_NUMPAD,
      platform: keyPlatform(),
    };
    if (up) pressed.delete(id);
    const sent = send(
      asks ? { ...input, shortcut_id: shell.pageFirst.expect(proxy, shortcut.run) } : input
    );
    if (sent && !up) pressed.set(id, input);
    else if (asks) shell.pageFirst.clear();
  };
  const insert = (text: string) => {
    if (text) send({ type: "text", text });
    reset();
  };
  // A composition or paste can emit another input event in the same task.
  const commit = (text: string) => {
    committed = text;
    insert(text);
    queueMicrotask(() => {
      committed = "";
    });
  };
  proxy.addEventListener("keydown", key, { signal });
  proxy.addEventListener("keyup", key, { signal });
  proxy.addEventListener(
    "compositionstart",
    () => {
      composing = true;
      committed = "";
    },
    { signal }
  );
  proxy.addEventListener(
    "compositionend",
    event => {
      composing = false;
      commit(event.data);
    },
    { signal }
  );
  proxy.addEventListener(
    "paste",
    event => {
      event.preventDefault();
      commit(event.clipboardData?.getData("text/plain") ?? "");
    },
    { signal }
  );
  proxy.addEventListener(
    "input",
    event => {
      if (composing) return;
      const text =
        (event instanceof InputEvent ? event.data : null) ?? proxy.value.replace("\u200b", "");
      if (text !== committed) insert(text);
      else reset();
      committed = "";
    },
    { signal }
  );
  return () => {
    for (const input of pressed.values())
      send({ ...input, action: "keyUp", text: "", modifiers: 0, repeat: false });
    pressed.clear();
    composing = false;
    committed = "";
    reset();
  };
}
