import type { BrowserShellKey } from "@/systems/browser";

import { eligiblePaletteKeyBinding, type PaletteKeyBinding } from "./cmd-palette-keymap";
import { isShortcutEligible } from "./shortcut-eligibility";
import type { DesktopBrowserChord } from "./desktop-shell-bridge";
import type { PrimaryShortcutModifier } from "./window-manager-shortcuts";

/** Tab, window and desktop commands. A page that took one of them would trap the operator. */
const RESERVED_COMMAND = /^(?:window|desktop)\./;

/** What the shell does with a key event while the operator works in a Browser window. */
export function browserShellKey(
  event: KeyboardEvent,
  bindings: readonly PaletteKeyBinding[],
  primaryModifier: PrimaryShortcutModifier,
  runCommand: (commandId: string) => void
): BrowserShellKey | undefined {
  const binding = eligiblePaletteKeyBinding(event, bindings, primaryModifier, "page");
  if (!binding) return undefined;
  const { commandId } = binding;
  const run = () => runCommand(commandId);
  if (commandId === "window.nav.back") return { kind: "back", run };
  if (RESERVED_COMMAND.test(commandId)) {
    // The shell's own listener runs these, by the rule for a text field. A format key stays there.
    const taken = isShortcutEligible(event, "text", primaryModifier === "meta");
    return taken ? { kind: "reserved", run } : undefined;
  }
  // The page keeps a chord whose command cannot run now.
  if (!binding.available && !binding.availabilityExempt) return undefined;
  return { kind: "page-first", run };
}

/** The keys of the address, reload, find, history and zoom, which a Browser takes first. */
const BROWSER_KEYS = ["l", "r", "f", "[", "]", "=", "+", "-", "0"];

/**
 * The keys that the desktop app must take from a page, or offer to it first. The app decides at
 * once, before the page gets the key, so it holds the answers of `browserShellKey`.
 */
export function browserDesktopKeymap(
  bindings: readonly PaletteKeyBinding[],
  primaryModifier: PrimaryShortcutModifier
): DesktopBrowserChord[] {
  const primary = {
    metaKey: primaryModifier === "meta",
    ctrlKey: primaryModifier === "control",
  };
  const modifiers = (event: KeyboardEvent) => ({
    alt: event.altKey,
    control: event.ctrlKey,
    meta: event.metaKey,
    shift: event.shiftKey,
  });
  const commands = bindings.flatMap(({ chords }) =>
    chords.flatMap(({ code, modifiers: names, physical }): DesktopBrowserChord[] => {
      const portable = names.has("meta") && !names.has("control");
      const event = new KeyboardEvent("keydown", {
        code,
        metaKey: portable ? primary.metaKey : names.has("meta"),
        ctrlKey: portable ? primary.ctrlKey : names.has("control"),
        altKey: names.has("alt"),
        shiftKey: names.has("shift"),
      });
      const key = browserShellKey(event, bindings, primaryModifier, () => {});
      return key
        ? [
            {
              ...modifiers(event),
              code,
              ...(physical ? { physical } : {}),
              page: key.kind === "page-first",
            },
          ]
        : [];
    })
  );
  const steps = ["ArrowLeft", "ArrowRight"].map(code => {
    const event = new KeyboardEvent("keydown", { code, altKey: true, ...primary });
    return { ...modifiers(event), code, page: false };
  });
  const window = BROWSER_KEYS.flatMap(key =>
    // Some layouts type "+" with Shift, and some do not.
    (key === "+" ? [false, true] : [false]).map(shiftKey => {
      const event = new KeyboardEvent("keydown", { key, shiftKey, ...primary });
      return { ...modifiers(event), key, page: false };
    })
  );
  // The first match counts. A command of the shell goes before a key of the Browser.
  return [...commands, ...steps, ...window];
}

/** ⌥⌘→ and ⌥⌘← show the next and the previous page of a Browser. */
export function browserPageStep(
  event: KeyboardEvent,
  primaryModifier: PrimaryShortcutModifier
): 1 | -1 | undefined {
  const apple = primaryModifier === "meta";
  if (event.metaKey !== apple || event.ctrlKey === apple) return undefined;
  if (!event.altKey || event.shiftKey) return undefined;
  if (event.code === "ArrowRight") return 1;
  return event.code === "ArrowLeft" ? -1 : undefined;
}
