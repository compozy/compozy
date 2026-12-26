import {
  isOwnCharacter,
  isPrimaryEditingKey,
  shortcutKeyCode,
} from "@compozy/i18n/keyboard-layout";
import type { WebContents } from "electron";

type Modifiers = Record<"alt" | "control" | "meta" | "shift", boolean>;

/** One key that the web shell uses, with the modifiers of this platform. */
export interface BrowserChord extends Modifiers {
  /** Operator overrides retain their physical code across layout changes. */
  physical?: boolean;
  /** The canonical key of a shell command. */
  code?: string;
  /** The character of a Browser key, for example `l` for the address. */
  key?: string;
  /** The page gets the key first, and the command runs only if the page does not use it. */
  page: boolean;
}

/** A key press that the web shell handles. */
export interface BrowserPress extends Modifiers {
  code: string;
  key: string;
}

/** A key press as an older web shell knows it. */
export type LegacyBrowserPress = Pick<BrowserPress, "key" | "meta">;

const modifierNames = ["alt", "control", "meta", "shift"] as const;
const chordLimit = 512;

function hasModifiers(value: Record<string, unknown>): boolean {
  return modifierNames.every(name => typeof value[name] === "boolean");
}

function shortText(value: unknown): value is string {
  return typeof value === "string" && value.length > 0 && value.length <= 32;
}

export function validBrowserPress(value: Record<string, unknown>): boolean {
  return shortText(value.code) && shortText(value.key) && hasModifiers(value);
}

function validChord(value: unknown): value is BrowserChord {
  if (!value || typeof value !== "object") return false;
  const chord = value as Record<string, unknown>;
  return (
    typeof chord.page === "boolean" &&
    (chord.physical === undefined ||
      (typeof chord.physical === "boolean" && shortText(chord.code))) &&
    hasModifiers(chord) &&
    // A key alone is text. The page always gets it.
    (chord.alt === true || chord.control === true || chord.meta === true) &&
    (chord.code === undefined ? shortText(chord.key) : shortText(chord.code))
  );
}

export function validBrowserKeymap(value: unknown): value is BrowserChord[] {
  return Array.isArray(value) && value.length <= chordLimit && value.every(validChord);
}

// Option on a Mac and AltGr on other systems type characters. The web shell has the same rule.
function typesCharacter(input: Electron.Input): boolean {
  if (!input.alt || input.meta) return false;
  if (process.platform === "darwin") {
    if (input.control) return false;
    return (
      input.key === "Dead" ||
      (/^[\x21-\x7e]$/u.test(input.key) && !isOwnCharacter(input.code, input.key))
    );
  }
  return input.control && input.key.length === 1 && !isOwnCharacter(input.code, input.key);
}

/** The chord of a key event. Composition and typed characters have none. */
export function matchBrowserChord(
  keymap: readonly BrowserChord[],
  input: Electron.Input
): BrowserChord | undefined {
  if (input.isComposing || typesCharacter(input)) return undefined;
  const key = input.key.toLowerCase();
  const code = shortcutKeyCode(input.code, input.key, input.alt);
  const apple = process.platform === "darwin";
  const primary = apple ? input.meta && !input.control : input.control && !input.meta;
  // A physical override can coincide with a native editing key on a different layout.
  if (primary && !input.alt && isPrimaryEditingKey(code, input.shift, apple)) return undefined;
  let fallback: BrowserChord | undefined;
  for (const chord of keymap) {
    if (!modifierNames.every(name => chord[name] === input[name])) continue;
    if (chord.physical) {
      if (chord.code === input.code) return chord;
    } else if (chord.code === undefined ? chord.key === key : chord.code === code) {
      fallback ??= chord;
    }
  }
  return fallback;
}

// The keymap belongs to the product page. It stays when the relay connects again.
const keymaps = new WeakMap<WebContents, readonly BrowserChord[]>();

export function setBrowserKeymap(product: WebContents, keymap: readonly BrowserChord[] | null) {
  if (keymap) keymaps.set(product, keymap);
  else keymaps.delete(product);
}

/** An older web shell sends no keymap. */
export function browserKeymap(product: WebContents): readonly BrowserChord[] | undefined {
  return keymaps.get(product);
}
