import { primaryShortcutModifier, shortcutLabel } from "@/systems/os";

type KeyChord = Pick<KeyboardEvent, "key" | "code" | "metaKey" | "ctrlKey" | "shiftKey" | "altKey">;

/** Cmd on Apple platforms, Ctrl elsewhere, with no other primary modifier held. */
function primaryHeld(event: KeyChord): boolean {
  const platform = typeof navigator === "undefined" ? "" : navigator.platform;
  return primaryShortcutModifier(platform) === "meta"
    ? event.metaKey && !event.ctrlKey
    : event.ctrlKey && !event.metaKey;
}

function keyIs(event: KeyChord, letter: string): boolean {
  return event.code === `Key${letter.toUpperCase()}` || event.key.toLowerCase() === letter;
}

/** Cmd/Ctrl+P: Go to file (explorer-scoped). */
export function isGoToFileChord(event: KeyChord): boolean {
  return primaryHeld(event) && !event.shiftKey && !event.altKey && keyIs(event, "p");
}

/** Cmd/Ctrl+Shift+F: Search file contents (explorer-scoped). */
export function isSearchChord(event: KeyChord): boolean {
  return primaryHeld(event) && event.shiftKey && !event.altKey && keyIs(event, "f");
}

/** Cmd/Ctrl+F: Find in file (viewer-scoped). */
export function isFindChord(event: KeyChord): boolean {
  return primaryHeld(event) && !event.shiftKey && !event.altKey && keyIs(event, "f");
}

/** Cmd/Ctrl+Shift+V: flip Source ↔ Preview (viewer-scoped), matching editors' Markdown preview. */
export function isPreviewChord(event: KeyChord): boolean {
  return primaryHeld(event) && event.shiftKey && !event.altKey && keyIs(event, "v");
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
