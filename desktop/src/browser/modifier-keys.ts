import type { BrowserWindow, WebContents } from "electron";

export type ModifierKey = "alt" | "control" | "meta" | "shift";

const keys: readonly (readonly [string, ModifierKey])[] = [
  ["Alt", "alt"],
  ["Control", "control"],
  ["Meta", "meta"],
  ["Shift", "shift"],
];

/**
 * The modifier keys that the operator holds. The mouse events of Electron do not carry them, so
 * they come from the key events of the shell and of its pages. The one that has the focus reports the
 * release, so a change of focus in the window does not clear them.
 */
export class ModifierKeys {
  readonly #held = new Set<ModifierKey>();

  constructor(window: BrowserWindow) {
    this.watch(window.webContents);
    // Another app gets the release of a key that goes there with the focus.
    window.on("blur", () => this.#held.clear());
  }

  watch(contents: WebContents): void {
    contents.on("before-input-event", (_event, input) => {
      for (const [key, name] of keys) {
        // The event of a modifier key does not have the same flag on each system.
        const held = input.key === key ? input.type === "keyDown" : input[name];
        if (held) this.#held.add(name);
        else this.#held.delete(name);
      }
    });
    // A closed page does not report the release of a key.
    contents.once("destroyed", () => this.#held.clear());
  }

  held(): ModifierKey[] {
    return [...this.#held];
  }
}

const windows = new WeakMap<BrowserWindow, ModifierKeys>();

/** The relay connects again, and the keys of its window stay. */
export function modifierKeys(window: BrowserWindow): ModifierKeys {
  let current = windows.get(window);
  if (!current) {
    current = new ModifierKeys(window);
    windows.set(window, current);
  }
  return current;
}
