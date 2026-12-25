export interface TerminalKeyPolicyOptions {
  /** The emulator has a selection, so the primary copy chord copies it. */
  hasSelection: boolean;
  /** Apple platforms use ⌘ as the primary modifier; Ctrl always belongs to the shell there. */
  apple: boolean;
  /** The host binds this keystroke to one of its own commands from the terminal. */
  isHostShortcut?: (event: KeyboardEvent) => boolean;
}

export function isApplePlatform(platform: string): boolean {
  return /^(?:Mac|iPhone|iPad|iPod)/i.test(platform);
}

/**
 * Whether the emulator lets a key go to the host instead of sending it to the shell.
 *
 * The primary modifier (⌘ on Apple, Ctrl elsewhere) keeps zoom, paste, the palette and,
 * with a selection, copy. Everything else is the host's only when it binds the chord;
 * an unbound chord, and so ⌃K, ⌃V and ⌃0 on macOS, reaches the shell.
 */
export function terminalReleasesKey(
  event: KeyboardEvent,
  { hasSelection, apple, isHostShortcut }: TerminalKeyPolicyOptions
): boolean {
  if (
    event.ctrlKey &&
    !event.metaKey &&
    !event.shiftKey &&
    !event.altKey &&
    ["c", "d", "l", "r", "w"].includes(event.key.toLowerCase())
  )
    return false;
  const primary = apple ? event.metaKey && !event.ctrlKey : event.ctrlKey && !event.metaKey;
  if (primary && !event.altKey) {
    switch (event.key.toLowerCase()) {
      case "+":
      case "=":
      case "-":
      case "0":
      case "k":
      case "v":
        return true;
      case "c":
        if (hasSelection && (apple || event.shiftKey)) return true;
        break;
      default:
        break;
    }
  }
  return isHostShortcut?.(event) ?? false;
}

/** Keys handled locally before xterm translates them to terminal input. */
export function terminalKeyAction(event: KeyboardEvent, apple: boolean, shell: boolean) {
  if (event.isComposing || event.getModifierState("AltGraph")) return null;
  const { altKey: alt, metaKey: meta, ctrlKey: ctrl, shiftKey: shift } = event;
  const key = event.key.toLowerCase();
  const primary = apple ? meta && !ctrl : ctrl && !meta;
  if (primary && !alt) {
    if (key === "+" || (!shift && key === "=")) return "zoom-in";
    if (!shift && key === "-") return "zoom-out";
    if (!shift && key === "0") return "zoom-reset";
  }
  if (shift && !alt && !meta && !ctrl) {
    if (key === "pageup") return "page-up";
    if (key === "pagedown") return "page-down";
    if (key === "enter" && shell) return "newline";
  }
  if (alt && !meta && !ctrl && !shift && shell) {
    if (key === "arrowleft") return "word-left";
    if (key === "arrowright") return "word-right";
    if (key === "backspace") return "delete-word";
  }
  if (alt || (apple ? !meta || ctrl : !ctrl || meta || !shift)) return null;
  if (shift && key === "k") return "clear";
  if (shift && key === "home") return "top";
  if (shift && key === "end") return "bottom";
  if (key === "a" && (!apple || !shift)) return "select-all";
  if (apple && !shift && shell) {
    if (key === "arrowleft") return "begin";
    if (key === "arrowright") return "end";
    if (key === "backspace") return "delete-line";
  }
  return null;
}
