/**
 * Keys typed while the first connection is still on its way.
 *
 * They keep their order and leave once, on the first writable moment. The limit covers a fast
 * typist and a short paste, not a script. The first input that does not fit closes the hold, so
 * the shell never gets a line with a hole in it.
 */
export const TERMINAL_EARLY_INPUT_LIMIT_BYTES = 4096;

export interface TerminalEarlyInput {
  text: string;
  bytes: number;
  full: boolean;
}

export const NO_EARLY_INPUT: TerminalEarlyInput = { text: "", bytes: 0, full: false };

const encoder = new TextEncoder();
const ESCAPE = String.fromCharCode(27);

/**
 * True for the emulator's own answers: device attributes, cursor position, mode, focus and color
 * reports. The replay asks for them again, and the shell already had its answer.
 */
export function isTerminalReport(data: string): boolean {
  if (!data.startsWith(ESCAPE)) return false;
  return /^(?:\[[?>=]?[\d;]*(?:[cRn]|\$y)|\[[IO]$|[\]P_].)/su.test(data.slice(ESCAPE.length));
}

export function holdEarlyInput(held: TerminalEarlyInput, data: string): TerminalEarlyInput {
  if (held.full || isTerminalReport(data)) return held;
  const bytes = held.bytes + encoder.encode(data).byteLength;
  if (bytes > TERMINAL_EARLY_INPUT_LIMIT_BYTES) return { ...held, full: true };
  return { text: held.text + data, bytes, full: false };
}
