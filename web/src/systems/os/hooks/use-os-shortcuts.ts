import { useEffect, useEffectEvent } from "react";
import { isImeKey } from "@compozy/ui";

import { eligiblePaletteKeyBinding, paletteKeyBindings } from "../lib/cmd-palette-keymap";
import type { PaletteRegistry } from "../lib/cmd-palette-types";
import { openShellDialog } from "../lib/shell-dialog";
import { primaryShortcutModifier } from "../lib/window-manager-shortcuts";

const PALETTE_OPEN_COMMAND_ID = "palette.open";
const NO_COMMANDS: readonly string[] = [];

function isInsidePalette(target: EventTarget | null): boolean {
  return (
    target instanceof Element && target.closest('[role="dialog"] [data-slot="command"]') !== null
  );
}

export interface OsShortcutOptions {
  /** Off while a blocking surface owns the shell (first-run setup). */
  enabled?: boolean;
  /** The commands that run over the open shell overlay, such as the one that closes it. */
  overlayCommandIds?: readonly string[];
  /** Escape stays the one hardcoded shell key; the registry owns every other chord. */
  onEscape: () => void;
}

/**
 * One registry-driven keydown listener.
 *
 * The chord grammar still lives in `window-manager-shortcuts`, but which
 * commands exist, what they are called, whether they are currently available
 * and what they do now all come from the daemon catalog — so a chord and its
 * palette row cannot disagree, and pressing one runs exactly what clicking the
 * other runs (ADR-006). Which surface may fire a chord is
 * `shortcut-eligibility`'s single policy, shared with the terminal.
 */
export function useOsShortcuts(
  registry: PaletteRegistry,
  run: (commandId: string) => void,
  { enabled = true, overlayCommandIds = NO_COMMANDS, onEscape }: OsShortcutOptions
): void {
  const handleKeyDown = useEffectEvent((event: KeyboardEvent) => {
    // An IME composition owns every key, Escape included (it cancels the composition).
    if (event.defaultPrevented || isImeKey(event)) return;
    if (event.key === "Escape") {
      if (!event.repeat) onEscape();
      return;
    }
    const binding = eligiblePaletteKeyBinding(
      event,
      paletteKeyBindings(registry),
      primaryShortcutModifier(navigator.platform)
    );
    if (!binding) return;
    // A shell dialog owns the keyboard while it is open, and so does the palette with the
    // destination picker it becomes: only the palette chord and the chords of the open
    // overlay run, so a window chord cannot change the layout behind it.
    // The chord is still swallowed there, so ⌘W cannot reach the browser either.
    const runsOverDialog =
      binding.commandId === PALETTE_OPEN_COMMAND_ID ||
      overlayCommandIds.includes(binding.commandId);
    if (!runsOverDialog && (isInsidePalette(event.target) || openShellDialog() !== null)) {
      event.preventDefault();
      return;
    }
    // A chord whose command is unavailable is still *bound* — swallowing the
    // keystroke is what keeps it from falling through to the browser, and the
    // seam reports the runtime's reason rather than acting. A held chord is
    // swallowed too, so holding ⌥H at the edge types nothing.
    event.preventDefault();
    if (event.repeat) return;
    if (!binding.available && !binding.availabilityExempt) return;
    run(binding.commandId);
  });

  useEffect(() => {
    if (!enabled) return undefined;
    const listener = (event: KeyboardEvent) => handleKeyDown(event);
    document.addEventListener("keydown", listener);
    return () => document.removeEventListener("keydown", listener);
  }, [enabled]);
}
