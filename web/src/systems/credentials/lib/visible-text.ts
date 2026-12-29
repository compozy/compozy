// Control, zero-width and direction characters. They can hide or reorder a part of a text.
const HIDDEN = /[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]/gu;

function mark(character: string): string {
  const code = character.codePointAt(0) ?? 0;
  if (code < 0x20) return String.fromCodePoint(0x2400 + code);
  return `<U+${code.toString(16).toUpperCase().padStart(4, "0")}>`;
}

/** Shows each hidden character of a text that an agent or a program wrote. */
export function visibleText(value: string): string {
  return value.replace(HIDDEN, mark);
}

/** The same, for a block that keeps its lines. */
export function visibleLines(value: string): string {
  return value.replace(/\r\n/g, "\n").split("\n").map(visibleText).join("\n");
}

const PLAIN_WORD = /^[\w@%+=:,./-]+$/;

function shellWord(value: string): string {
  if (PLAIN_WORD.test(value)) return value;
  return `'${visibleText(value).replaceAll("'", `'\\''`)}'`;
}

/** The complete command. Quotes show where each argument starts and ends. */
export function commandLine(command: string, args: readonly string[]): string {
  return [command, ...args].map(shellWord).join(" ");
}
