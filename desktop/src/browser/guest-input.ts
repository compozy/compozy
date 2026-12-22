import type { WebContents } from "electron";
import { gateSending } from "./gate-host";
import { isBrowserShortcut } from "./renderer-bridge";

type Input = Electron.KeyboardInputEvent | Electron.MouseInputEvent;

// Keep both halves of a press while a takeover releases the previous writer's keys.
export class GuestInput {
  readonly #pending: Input[] = [];
  #replaying = false;
  constructor(
    guest: WebContents,
    locked: () => boolean,
    blocked: (press: boolean) => boolean,
    shortcut: (key: string, meta: boolean) => void
  ) {
    guest.on("before-input-event", (event, input) => {
      if (this.#replaying || gateSending()) return;
      if (locked()) {
        event.preventDefault();
        return;
      }
      if (
        (input.meta || input.control) &&
        !input.alt &&
        !input.isComposing &&
        (!input.shift || input.key === "+") &&
        isBrowserShortcut(input.key.toLowerCase())
      ) {
        event.preventDefault();
        if (input.type === "keyDown" && !input.isAutoRepeat)
          shortcut(input.key.toLowerCase(), input.meta);
        return;
      }
      const modifier = input.key === "Meta" || input.key === "Control";
      if (!blocked(!modifier && input.type === "keyDown")) return;
      event.preventDefault();
      if (input.type !== "keyDown" && input.type !== "keyUp") return;
      const modifiers: NonNullable<Electron.KeyboardInputEvent["modifiers"]> = [];
      if (input.control) modifiers.push("control");
      if (input.alt) modifiers.push("alt");
      if (input.meta) modifiers.push("meta");
      if (input.shift) modifiers.push("shift");
      this.#enqueue({ type: input.type, keyCode: input.key, modifiers });
      if (input.type === "keyDown" && input.key.length === 1 && !input.control && !input.meta) {
        this.#enqueue({ type: "char", keyCode: input.key, modifiers });
      }
    });
    guest.on("before-mouse-event", (event, mouse) => {
      if (this.#replaying || gateSending()) return;
      if (locked()) {
        event.preventDefault();
        return;
      }
      if (!blocked(mouse.type === "mouseDown")) return;
      event.preventDefault();
      if (mouse.type === "mouseDown" || mouse.type === "mouseUp") this.#enqueue({ ...mouse });
    });
  }

  #enqueue(input: Input) {
    if (this.#pending.length < 64) this.#pending.push(input);
  }

  discard() {
    this.#pending.length = 0;
  }

  replay(guest: WebContents) {
    this.#replaying = true;
    try {
      for (const input of this.#pending.splice(0)) guest.sendInputEvent(input);
    } finally {
      this.#replaying = false;
    }
  }
}
