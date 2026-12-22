import type { WebContents } from "electron";
import {
  matchBrowserChord,
  type BrowserChord,
  type BrowserPress,
  type LegacyBrowserPress,
} from "./browser-keymap";
import type { GuestFence } from "./guest-fence";
import type { ModifierKey } from "./modifier-keys";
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
  if (!(input.meta || input.control) || input.alt || input.isComposing) return undefined;
  const key = input.key.toLowerCase();
  if ((input.shift && key !== "+") || !isBrowserShortcut(key)) return undefined;
  return { key, meta: input.meta };
}

/** Input of the operator that went to the page. */
export interface DeliveredInput {
  typed: boolean;
  /** Set for a press. A link opens in the background with Control, Command or the middle button. */
  press?: { foreground: boolean } | undefined;
  /** A key that the page gets before the shell. */
  offered?: BrowserPress | undefined;
}

interface GuestInputHost {
  locked: () => boolean;
  blocked: (press: boolean) => boolean;
  /** The keys of the web shell. An older one sends none. */
  keymap: () => readonly BrowserChord[] | undefined;
  /** The modifier keys that the operator holds. A mouse event of Electron does not have them. */
  modifiers: () => ModifierKey[];
  /** A key that the shell takes before the page. */
  shortcut: (press: BrowserPress | LegacyBrowserPress) => void;
  delivered: (input: DeliveredInput) => void;
}

// A held key or a modifier alone does not ask the page for anything.
function causes({ isAutoRepeat, key }: Electron.Input): boolean {
  return !isAutoRepeat && !["Alt", "AltGraph", "Shift"].includes(key);
}

function opensInFront(button: string | undefined, modifiers: readonly ModifierKey[]): boolean {
  return button !== "middle" && !modifiers.includes("control") && !modifiers.includes("meta");
}

/**
 * A move names the button that the operator holds, or `none`. The app must not remember the press,
 * because its release can go to another place: the agent takes control, or the system drags a link.
 */
function drags({ type, button }: Electron.MouseInputEvent): boolean {
  return type === "mouseMove" && ["left", "middle", "right"].includes(button ?? "");
}

interface CommandMouse {
  type: Electron.MouseInputEvent["type"];
  button: unknown;
}

const commandEvents = new Map<unknown, CommandMouse["type"]>([
  ["mousePressed", "mouseDown"],
  ["mouseReleased", "mouseUp"],
  ["mouseMoved", "mouseMove"],
]);

// Chromium hit-tests a debugger click across frame boundaries. Electron sends a replay
// through sendInputEvent to the main frame, even when the operator clicked a child frame.
function frameMouse(input: Electron.MouseInputEvent, zoom: number) {
  const { button = "left", modifiers = [] } = input;
  const pressed = input.type === "mouseDown";
  return {
    type: pressed ? "mousePressed" : "mouseReleased",
    x: input.x / zoom,
    y: input.y / zoom,
    button,
    buttons: pressed ? { left: 1, right: 2, middle: 4 }[button] : 0,
    clickCount: input.clickCount ?? 1,
    modifiers:
      (modifiers.includes("alt") ? 1 : 0) |
      (modifiers.includes("control") ? 2 : 0) |
      (modifiers.includes("meta") ? 4 : 0) |
      (modifiers.includes("shift") ? 8 : 0),
  };
}

// Keep both halves of a press while a takeover releases the previous writer's keys.
export class GuestInput {
  readonly #pending: { input: Input; delivers: DeliveredInput | undefined }[] = [];
  /** Mouse events of debugger commands that did not arrive yet. */
  readonly #commands = new Set<CommandMouse>();
  #sending: CommandMouse | undefined;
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
      const delivers = press
        ? {
            typed: typesText(input),
            press: causes(input) ? { foreground: !input.control && !input.meta } : undefined,
            offered,
          }
        : undefined;
      if (!blocked(press)) {
        if (delivers) delivered(delivers);
        return;
      }
      event.preventDefault();
      if (input.type !== "keyDown" && input.type !== "keyUp") return;
      const modifiers: NonNullable<Electron.KeyboardInputEvent["modifiers"]> = [];
      if (input.control) modifiers.push("control");
      if (input.alt) modifiers.push("alt");
      if (input.meta) modifiers.push("meta");
      if (input.shift) modifiers.push("shift");
      this.#enqueue({ type: input.type, keyCode: input.key, modifiers }, delivers);
      if (input.type === "keyDown" && sendsCharacter(input)) {
        this.#enqueue({ type: "char", keyCode: input.key, modifiers });
      }
    });
    guest.on("before-mouse-event", (event, mouse) => {
      if (this.#replaying || this.#fromCommand(mouse)) return;
      if (locked()) {
        event.preventDefault();
        return;
      }
      const press = mouse.type === "mouseDown";
      const modifiers = host.modifiers();
      const delivers = {
        typed: false,
        press: press ? { foreground: opensInFront(mouse.button, modifiers) } : undefined,
      };
      if (!blocked(press)) {
        // Scroll is a passive action, as in a streamed page. It does not keep the operator's control.
        if (press || drags(mouse)) delivered(delivers);
        return;
      }
      event.preventDefault();
      if (press) this.#enqueue({ ...mouse, modifiers }, delivers);
      else if (mouse.type === "mouseUp") this.#enqueue({ ...mouse, modifiers });
    });
  }

  /**
   * Electron reports the mouse of a debugger command as input of the operator, without a mark. If
   * the guest stops that event, Chromium still answers the command with success.
   */
  async command(
    params: Record<string, unknown> | undefined,
    send: () => Promise<unknown>
  ): Promise<unknown> {
    const type = commandEvents.get(params?.type);
    if (!type) return send();
    const command = { type, button: params?.button };
    this.#commands.add(command);
    try {
      this.#sending = command;
      const answer = send();
      this.#sending = undefined;
      return await answer;
    } finally {
      this.#sending = undefined;
      this.#commands.delete(command);
    }
  }

  /**
   * Each command lets one event through. The event arrives during the call that sends the command,
   * and no input of the operator can arrive in that call. Only a cross-site frame can delay it,
   * because Chromium asks the page for the target. The position is then relative to that frame, so
   * the type and the button identify the command.
   */
  #fromCommand({ type, button }: Electron.MouseInputEvent): boolean {
    if (this.#sending) return this.#sending.type === type && this.#commands.delete(this.#sending);
    for (const command of this.#commands)
      if (command.type === type && (type === "mouseMove" || command.button === button))
        return this.#commands.delete(command);
    return false;
  }

  /** `delivers` is set for a press only. */
  #enqueue(input: Input, delivers?: DeliveredInput) {
    if (this.#pending.length < 64) this.#pending.push({ input, delivers });
  }

  discard() {
    this.#pending.length = 0;
  }

  replay(guest: WebContents, fence: GuestFence) {
    for (const { input, delivers } of this.#pending.splice(0)) {
      // The page can answer the input at once, and then its cause must exist.
      if (delivers) this.#host.delivered(delivers);
      if (
        (input.type === "mouseDown" || input.type === "mouseUp") &&
        guest.mainFrame.frames.length > 0 &&
        guest.debugger.isAttached()
      ) {
        fence.replayMouse(frameMouse(input, guest.getZoomFactor()));
        continue;
      }
      this.#replaying = true;
      try {
        guest.sendInputEvent(input);
      } finally {
        this.#replaying = false;
      }
    }
  }
}
