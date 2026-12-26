const CLIPBOARD_AND_SELECT = new Set(["KeyA", "KeyC", "KeyV", "KeyX"]);

/** Text controls own primary-modifier editing keys, including Undo on the active layout. */
export function isPrimaryEditingKey(code: string, shift: boolean, apple: boolean): boolean {
  if (code === "KeyZ") return true;
  if (shift) return false;
  return (!apple && code === "KeyY") || CLIPBOARD_AND_SELECT.has(code);
}

/** The US characters of the punctuation keys, unshifted and shifted. */
const PUNCTUATION_CHARACTERS: Readonly<Record<string, string>> = {
  Backquote: "`~",
  Minus: "-_",
  Equal: "=+",
  BracketLeft: "[{",
  BracketRight: "]}",
  Backslash: "\\|",
  Semicolon: ";:",
  Quote: "'\"",
  Comma: ",<",
  Period: ".>",
  Slash: "/?",
};

/** Whether `key` is the character the physical key prints by itself. */
export function isOwnCharacter(code: string, key: string): boolean {
  if (code.startsWith("Key")) return key.toLowerCase() === code.slice(3).toLowerCase();
  if (code.startsWith("Digit")) return key === code.slice(5);
  return PUNCTUATION_CHARACTERS[code]?.includes(key) ?? false;
}

const punctuationCodes = new Map(
  Object.entries(PUNCTUATION_CHARACTERS).flatMap(([code, characters]) =>
    [...characters].map(character => [character, code] as const)
  )
);

/**
 * The chord grammar names US keys. Resolve the character that the active layout produced.
 * Number rows, named keys, Option symbols and letters outside ASCII retain their physical bindings.
 */
export function shortcutKeyCode(code: string, key: string, alt: boolean): string {
  if (key === "Dead" || key === "Process") return "";
  if (!key || key.length !== 1 || code.startsWith("Digit") || code.startsWith("Numpad"))
    return code;
  if (/^[A-Za-z]$/u.test(key)) return `Key${key.toUpperCase()}`;
  if (alt || /^\p{L}$/u.test(key)) return code;
  const punctuation = punctuationCodes.get(key);
  if (punctuation) return punctuation;
  // A different symbol at the US bracket position must never run a bracket command.
  return Object.hasOwn(PUNCTUATION_CHARACTERS, code) ? "" : code;
}
