import { useEffect, useEffectEvent } from "react";

import type { BrowserShell } from "@/systems/browser";

import { usePaletteRegistry } from "../../../hooks/use-palette-registry";
import {
  browserDesktopKeymap,
  browserPageStep,
  browserShellKey,
} from "../../../lib/browser-shell-key";
import { desktopBrowserBridge } from "../../../lib/desktop-shell-bridge";
import { paletteKeyBindings, type PaletteKeyBinding } from "../../../lib/cmd-palette-keymap";
import { raisePaletteCommand } from "../../../lib/raise-palette-command";
import { primaryShortcutModifier } from "../../../lib/window-manager-shortcuts";

/** The keys of a Browser window in every view, and its reading of the shell's effective keymap. */
export function useBrowserWindowKeys({
  active,
  onStep,
}: {
  /** The window has the focus and is on screen. */
  active: boolean;
  /** Shows the next or the previous page of the strip. */
  onStep: (step: 1 | -1) => void;
}): BrowserShell["match"] {
  const bindings = paletteKeyBindings(usePaletteRegistry());
  const match = (event: KeyboardEvent) =>
    browserShellKey(
      event,
      bindings,
      primaryShortcutModifier(navigator.platform),
      raisePaletteCommand
    );
  const stepPage = useEffectEvent((event: KeyboardEvent) => {
    const step = browserPageStep(event, primaryShortcutModifier(navigator.platform));
    if (!active || !step || event.defaultPrevented || event.isComposing || match(event)) return;
    if (
      event.target instanceof Element &&
      event.target.closest('[role="dialog"],[role="menu"],[role="listbox"]')
    )
      return;
    event.preventDefault();
    event.stopPropagation();
    if (!event.repeat) onStep(step);
  });
  // The page takes ⌘R when it can. In every other view the key must not reload CompozyOS.
  const keepShell = useEffectEvent((event: KeyboardEvent) => {
    if (!active || event.altKey || event.shiftKey || event.key.toLowerCase() !== "r") return;
    if (event.metaKey || event.ctrlKey) event.preventDefault();
  });
  useEffect(() => {
    const listening = new AbortController();
    const { signal } = listening;
    window.addEventListener("keydown", event => stepPage(event), { signal, capture: true });
    window.addEventListener("keydown", event => keepShell(event), { signal });
    return () => listening.abort();
  }, []);
  useDesktopKeymap(bindings);
  return match;
}

/** Gives the desktop app the keys of the shell, again after each change of the keymap. */
function useDesktopKeymap(bindings: readonly PaletteKeyBinding[]) {
  const keymap = desktopBrowserBridge()?.setKeymap
    ? JSON.stringify(browserDesktopKeymap(bindings, primaryShortcutModifier(navigator.platform)))
    : undefined;
  useEffect(() => {
    if (!keymap) return;
    void desktopBrowserBridge()
      ?.setKeymap?.(JSON.parse(keymap))
      .catch((error: unknown) => {
        console.warn("Failed to give the keymap to the desktop app", error);
      });
  }, [keymap]);
}
