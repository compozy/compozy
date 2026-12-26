import { quoteArgument } from "@/features/needs-you/terminal-request";

/** The first picture of a control character. Its order is the order of the characters. */
const CONTROL_PICTURES = 0x2400;
const DELETE = 0x7f;
const DELETE_PICTURE = "\u2421";
const LINE_FEED = 0x0a;

/** Characters that have no shape, or that change the order of the text around them. */
const HIDDEN: readonly (readonly [number, number])[] = [
  [0x80, 0x9f],
  [0xad, 0xad],
  [0x61c, 0x61c],
  [0x180e, 0x180e],
  [0x200b, 0x200f],
  [0x2028, 0x202e],
  [0x2060, 0x206f],
  [0xfeff, 0xfeff],
  [0xfff9, 0xfffb],
  [0xe0000, 0xe007f],
];

function visible(character: string): string {
  const code = character.codePointAt(0) ?? 0;
  if (code === LINE_FEED) return `${String.fromCodePoint(CONTROL_PICTURES + code)}\n`;
  if (code < 0x20) return String.fromCodePoint(CONTROL_PICTURES + code);
  if (code === DELETE) return DELETE_PICTURE;
  const hidden = HIDDEN.some(([first, last]) => code >= first && code <= last);
  return hidden ? `<U+${code.toString(16).toUpperCase().padStart(4, "0")}>` : character;
}

/**
 * Shows each control character. A text of the agent could otherwise look different from what the
 * computer runs.
 */
export function visibleText(text: string): string {
  return Array.from(text, visible).join("");
}

/** The complete command as one line that a shell reads the same way. Nothing is cut. */
export function visibleCommand(command: string, args: readonly string[]): string {
  return visibleText([command, ...args].map(quoteArgument).join(" "));
}
