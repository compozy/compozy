import type { WebContents } from "electron";
import {
  matchBrowserChord,
  type BrowserChord,
  type BrowserPress,
  type LegacyBrowserPress,
} from "./browser-keymap";
import { isBrowserShortcut } from "./renderer-bridge";

type Input = Electron.KeyboardInputEvent | Electron.MouseInputEvent;

// AltGr arrives as Control and Alt together.
function altGraph(input: Electron.Input): boolean {
  return input.control && input.alt && !input.meta && input.key.length === 1;
}

// The daemon applies the same rule to streamed input: text counts, other keys do not.
function typesText(input: Electron.Input): boolean {
  if (input.isComposing) return true;
  if (altGraph(input)) return true;
  if (input.control || input.meta) return !input.alt && input.key.toLowerCase() === "v";
  return input.key.length === 1 || input.key === "Enter" || input.key === "Dead";
}

// A held key needs its own `char` event, because Electron does not derive one on replay.
function sendsCharacter(input: Electron.Input): boolean {
  // On macOS, Control and Option together are a shortcut and insert no text.
  if (altGraph(input)) return process.platform !== "darwin";
  return input.key.length === 1 && !input.control && !input.meta;
}

function pressOf({ code, key, alt, control, meta, shift }: Electron.Input): BrowserPress {
  return { code, key, alt, control, meta, shift };
}

// An older web shell sends no keymap, and it knows only these keys. Remove in v0.10.0.
function legacyPress(input: Electron.Input): LegacyBrowserPress | undefined {
  const key = input.key.toLowerCase();
  if (!(input.meta || input.control) || input.alt || input.isComposing) return undefined;
  if ((input.shift && key !== "+") || !isBrowserShortcut(key)) return undefined;
  return { key, meta: input.meta };
}

interface GuestInputHost {
  locked: () => boolean;
  blocked: (press: boolean) => boolean;
  /** The keys of the web shell. An older one sends none. */
  keymap: () => readonly BrowserChord[] | undefined;
  /** A key that the shell takes before the page. */
  shortcut: (press: BrowserPress | LegacyBrowserPress) => void;
  /** Input of the operator that goes to the page. `offered` is a key that the page gets first. */
  delivered: (typed: boolean, offered?: BrowserPress) => void;
}

function dragging(mouse: Electron.MouseInputEvent): boolean {
  return mouse.modifiers?.some(name => /button/iu.test(name)) ?? false;
}

// Keep both halves of a press while a takeover releases the previous writer's keys.
export class GuestInput {
  readonly #pending: { input: Input; typed: boolean | undefined; offered?: BrowserPress }[] = [];
  readonly #host: GuestInputHost;
  #replaying = false;
  constructor(guest: WebContents, host: GuestInputHost) {
    this.#host = host;
    const { locked, blocked, delivered } = host;
    guest.on("before-input-event", (event, input) => {
      if (this.#replaying) return;
      if (locked()) {
        event.preventDefault();
        return;
      }
      const keymap = host.keymap();
      const chord = keymap && matchBrowserChord(keymap, input);
      const taken = keymap ? chord && !chord.page && pressOf(input) : legacyPress(input);
      if (taken) {
        event.preventDefault();
        if (input.type === "keyDown" && !input.isAutoRepeat) host.shortcut(taken);
        return;
      }
      const modifier = input.key === "Meta" || input.key === "Control";
      const press = !modifier && input.type === "keyDown";
      const offered = chord && press && !input.isAutoRepeat ? pressOf(input) : undefined;
      if (!blocked(press)) {
        if (press) delivered(typesText(input), offered);
        return;
      }
      event.preventDefault();
      if (input.type !== "keyDown" && input.type !== "keyUp") return;
      const modifiers: NonNullable<Electron.KeyboardInputEvent["modifiers"]> = [];
      if (input.control) modifiers.push("control");
      if (input.alt) modifiers.push("alt");
      if (input.meta) modifiers.push("meta");
      if (input.shift) modifiers.push("shift");
      this.#enqueue(
        { type: input.type, keyCode: input.key, modifiers },
        press ? typesText(input) : undefined,
        offered
      );
      if (input.type === "keyDown" && sendsCharacter(input)) {
        this.#enqueue({ type: "char", keyCode: input.key, modifiers });
      }
    });
    guest.on("before-mouse-event", (event, mouse) => {
      if (this.#replaying) return;
      if (locked()) {
        event.preventDefault();
        return;
      }
      const press = mouse.type === "mouseDown";
      if (!blocked(press)) {
        if (press || mouse.type === "mouseWheel" || (mouse.type === "mouseMove" && dragging(mouse)))
          delivered(false);
        return;
      }
      event.preventDefault();
      if (press) this.#enqueue({ ...mouse }, false);
      else if (mouse.type === "mouseUp") this.#enqueue({ ...mouse });
    });
  }

  /** `typed` is set for a press only. */
  #enqueue(input: Input, typed?: boolean, offered?: BrowserPress) {
    if (this.#pending.length < 64) this.#pending.push({ input, typed, offered });
  }

  discard() {
    this.#pending.length = 0;
  }

  replay(guest: WebContents) {
    this.#replaying = true;
    try {
      for (const { input, typed, offered } of this.#pending.splice(0)) {
        guest.sendInputEvent(input);
        if (typed !== undefined) this.#host.delivered(typed, offered);
      }
    } finally {
      this.#replaying = false;
    }
  }
}
