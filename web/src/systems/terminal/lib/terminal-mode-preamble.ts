/**
 * The modes the daemon restores before it sends a screen or a replay.
 *
 * Only the daemon's canonical DEC mode list and the keypad switches pass. A
 * query or an OSC string in that place would make the emulator answer, or act
 * on, bytes that no program is writing now.
 */
const REPLAYABLE_MODE = /^(?:[=>]|\[\?(?:1|7|9|25|47|100[023456]|101[56]|104[79]|2004)[hl])$/;
const SCREEN_SWITCH = /\[\?(?:47|1047|1049)([hl])/g;
const RESET = "\x1bc";
const MAX_PREAMBLE_LENGTH = 256;

/** The modes behind the leading reset, or null when the preamble is absent or not canonical. */
export function terminalPreambleModes(preamble = ""): string | null {
  if (!preamble || preamble.length > MAX_PREAMBLE_LENGTH) return null;
  const modes = preamble.startsWith(RESET) ? preamble.slice(RESET.length) : preamble;
  if (modes === "") return "";
  if (!modes.startsWith("\x1b")) return null;
  return modes
    .slice(1)
    .split("\x1b")
    .every(mode => REPLAYABLE_MODE.test(mode))
    ? modes
    : null;
}

/** Whether these modes leave the emulator on the screen of a full-screen program. */
export function selectsAlternateScreen(modes: string): boolean {
  return [...modes.matchAll(SCREEN_SWITCH)].at(-1)?.[1] === "h";
}
