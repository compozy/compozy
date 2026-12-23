import { useEffect } from "react";

import { publishSessionTerminalInputWaiting } from "@/systems/session/lib/session-terminal-input-waiting";

import type { OsAttentionSections } from "../lib/attention-model";
import { terminalInputRows } from "../lib/terminal-input-notices";

/** Lets the session rows show which sessions wait in a terminal, from the bell's own list. */
export function useTerminalInputWaiting({ needsYou }: OsAttentionSections): void {
  const key = [
    ...new Set(terminalInputRows(needsYou).flatMap(row => row.waitingSessionIds ?? [])),
  ].join(" ");
  useEffect(() => {
    publishSessionTerminalInputWaiting(key === "" ? [] : key.split(" "));
  }, [key]);
  useEffect(() => () => publishSessionTerminalInputWaiting([]), []);
}
