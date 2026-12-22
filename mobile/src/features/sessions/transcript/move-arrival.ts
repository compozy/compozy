const OPEN_TAG = "<compozy-environment-change>";
const CLOSE_TAG = "</compozy-environment-change>";
const HEAD = /^This session moved from (.+?) to (.+)\.$/u;

/** What a message says about the move that brought the session to its computer. */
export interface MoveArrival {
  /** The facts that the computer told the agent, one per line. */
  facts: string;
  /** What the user wrote after them. */
  rest: string;
}

/**
 * Reads the block that a computer puts before the first message after a move. The user reads it as
 * a notice, and the bubble keeps only the words of the user.
 */
export function parseMoveArrival(text: string): MoveArrival | null {
  if (!text.startsWith(OPEN_TAG)) return null;
  const end = text.indexOf(CLOSE_TAG);
  if (end < 0) return null;
  const lines = text
    .slice(OPEN_TAG.length, end)
    .split("\n")
    .map(line => line.trim())
    .filter(Boolean);
  if (!HEAD.test(lines[0] ?? "")) return null;
  return { facts: lines.join("\n"), rest: text.slice(end + CLOSE_TAG.length).trim() };
}
