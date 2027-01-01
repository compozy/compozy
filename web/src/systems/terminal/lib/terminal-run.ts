import type { TerminalInfo } from "../types";

/** The run of a row. A daemon that does not number the runs has only the first one. */
export function terminalRun(terminal: Pick<TerminalInfo, "run">): number {
  return terminal.run ?? 1;
}
