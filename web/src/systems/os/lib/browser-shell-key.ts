import type { BrowserShellKey } from "@/systems/browser";

import { eligiblePaletteKeyBinding, type PaletteKeyBinding } from "./cmd-palette-keymap";
import { isShortcutEligible } from "./shortcut-eligibility";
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
