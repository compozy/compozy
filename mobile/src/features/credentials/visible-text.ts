import { quoteArgument } from "@/features/needs-you/terminal-request";

/** The first picture of a control character. Its order is the order of the characters. */
const CONTROL_PICTURES = 0x2400;

/**
 * Control, format and separator characters. They have no shape, or they change the order of the text
 * around them. The web app uses the same categories in its `visible-text.ts`.
 */
const HIDDEN = /[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]/gu;

function mark(character: string): string {
  const code = character.codePointAt(0) ?? 0;
  if (code >= 0x20) return `<U+${code.toString(16).toUpperCase().padStart(4, "0")}>`;
  const picture = String.fromCodePoint(CONTROL_PICTURES + code);
  return character === "\n" ? `${picture}\n` : picture;
}

/**
 * Shows each hidden character, and keeps the line breaks. A text of the agent could otherwise look
 * different from what the computer runs.
 */
export function visibleText(text: string): string {
  return text.replace(HIDDEN, mark);
}

/** The complete command as one line that a shell reads the same way. Nothing is cut. */
export function visibleCommand(command: string, args: readonly string[]): string {
  return visibleText([command, ...args].map(quoteArgument).join(" "));
}
