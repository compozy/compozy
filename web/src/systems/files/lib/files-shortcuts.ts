import { primaryShortcutModifier, shortcutLabel } from "@/systems/os";
import { isEditableTarget } from "@/systems/session";

type KeyChord = Pick<KeyboardEvent, "key" | "code" | "metaKey" | "ctrlKey" | "shiftKey" | "altKey">;

function primaryIsCommand(): boolean {
  const platform = typeof navigator === "undefined" ? "" : navigator.platform;
  return primaryShortcutModifier(platform) === "meta";
}

/** Cmd on Apple platforms, Ctrl elsewhere, with no other primary modifier held. */
function primaryHeld(event: KeyChord): boolean {
  return primaryIsCommand() ? event.metaKey && !event.ctrlKey : event.ctrlKey && !event.metaKey;
}

function keyIs(event: KeyChord, letter: string): boolean {
  return event.code === `Key${letter.toUpperCase()}` || event.key.toLowerCase() === letter;
}

/**
 * True while a text field may turn the keys into a character. Alt composes one (Alt+Z is `ż` on a
 * Polish Mac), and so does AltGr, which Windows reports as Ctrl+Alt. Cmd never does.
 */
export function composesText(event: KeyChord & Pick<KeyboardEvent, "target">): boolean {
  return event.altKey && !event.metaKey && isEditableTarget(event.target);
}

/** Cmd/Ctrl+P: Go to file (explorer-scoped). */
export function isGoToFileChord(event: KeyChord): boolean {
  return primaryHeld(event) && !event.shiftKey && !event.altKey && keyIs(event, "p");
}

/** Cmd/Ctrl+Shift+F: Search file contents (explorer-scoped). */
export function isSearchChord(event: KeyChord): boolean {
  return primaryHeld(event) && event.shiftKey && !event.altKey && keyIs(event, "f");
}

/** Cmd/Ctrl+[ and Cmd/Ctrl+]: Back and Forward through the opened files (Files window). */
export function historyChord(event: KeyChord): -1 | 1 | null {
  if (!primaryHeld(event) || event.shiftKey || event.altKey) return null;
  if (event.code === "BracketLeft" || event.key === "[") return -1;
  if (event.code === "BracketRight" || event.key === "]") return 1;
  return null;
}

/** The two chords as a tooltip shows them. */
export function historyShortcuts(): { back: string; forward: string } {
  const primary = primaryIsCommand() ? "meta" : "control";
  return {
    back: shortcutLabel("meta+BracketLeft", primary),
    forward: shortcutLabel("meta+BracketRight", primary),
  };
}

/** Cmd/Ctrl+F: Find in file (viewer-scoped). */
export function isFindChord(event: KeyChord): boolean {
  return primaryHeld(event) && !event.shiftKey && !event.altKey && keyIs(event, "f");
}

/** Cmd/Ctrl+Shift+V: flip Source ↔ Preview (viewer-scoped), matching editors' Markdown preview. */
export function isPreviewChord(event: KeyChord): boolean {
  return primaryHeld(event) && event.shiftKey && !event.altKey && keyIs(event, "v");
}

/** Cmd/Ctrl+Alt+C: Copy absolute path (explorer-scoped). Option changes `key`, never `code`. */
export function isCopyAbsolutePathChord(event: KeyChord): boolean {
  return primaryHeld(event) && event.altKey && !event.shiftKey && keyIs(event, "c");
}

/** Cmd/Ctrl+Alt+Shift+C: Copy relative path (explorer-scoped). */
export function isCopyRelativePathChord(event: KeyChord): boolean {
  return primaryHeld(event) && event.altKey && event.shiftKey && keyIs(event, "c");
}

/** The two chords as a menu shows them. */
export function copyPathShortcuts(): { copyAbsolute: string; copyRelative: string } {
  const primary = primaryIsCommand() ? "meta" : "control";
  return {
    copyAbsolute: shortcutLabel("meta+alt+KeyC", primary),
    copyRelative: shortcutLabel("meta+alt+shift+KeyC", primary),
  };
}

/** Alt+Z: wrap long lines (viewer-scoped), as in VS Code. */
export function isWrapChord(event: KeyChord): boolean {
  return (
    event.altKey && !event.ctrlKey && !event.metaKey && !event.shiftKey && event.code === "KeyZ"
  );
}

/** Ctrl+G on every platform, Apple ones included: Go to line (viewer-scoped). */
export function isGoToLineChord(event: KeyChord): boolean {
  return event.ctrlKey && !event.metaKey && !event.shiftKey && !event.altKey && keyIs(event, "g");
}

export function wrapShortcutLabel(): string {
  return shortcutLabel("alt+KeyZ");
}

export function goToLineShortcutLabel(): string {
  return shortcutLabel("control+KeyG");
}
