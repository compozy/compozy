import { useEffect, useState } from "react";

import { exitNoticeFromTerminal } from "../lib/terminal-exit";
import type { TerminalPaneState } from "../stores/terminal-store";
import type { TerminalInfo } from "../types";

const RETENTION_REFRESH_MS = 30_000;
/** A connection that settles inside this beat says nothing at all. */
const CONNECTING_DELAY_MS = 150;

/** True once `active` has lasted for the delay. */
function useSustained(active: boolean, delayMs: number): boolean {
  const [sustained, setSustained] = useState(false);
  if (!active && sustained) setSustained(false);
  useEffect(() => {
    if (!active) return undefined;
    const timer = window.setTimeout(() => setSustained(true), delayMs);
    return () => window.clearTimeout(timer);
  }, [active, delayMs]);
  return active && sustained;
}

export function useTerminalPaneStatus(terminal: TerminalInfo, pane: TerminalPaneState | undefined) {
  // A terminal that exited before this pane attached has no live EXIT frame to
  // observe. Its outcome is still the daemon's, recorded on the terminal.
  const exit = pane?.exit ?? exitNoticeFromTerminal(terminal);
  const [retentionNow, setRetentionNow] = useState(() => Date.now());
  useEffect(() => {
    if (exit === null) return undefined;
    const timer = window.setInterval(() => setRetentionNow(Date.now()), RETENTION_REFRESH_MS);
    return () => window.clearInterval(timer);
  }, [exit]);

  const status = pane?.status ?? "connecting";
  const awaitingFirstFrame = exit === null && (status === "connecting" || status === "idle");
  const showConnecting = useSustained(
    exit === null &&
      (status === "connecting" || status === "reconnecting" || status === "resyncing"),
    CONNECTING_DELAY_MS
  );
  const viewers = pane?.viewers ?? terminal.viewers;
  const settledCols = pane?.status === "connected" ? pane.cols : null;
  const settledRows = pane?.status === "connected" ? pane.rows : null;

  return {
    awaitingFirstFrame,
    exit,
    retentionNow,
    settledCols,
    settledRows,
    showConnecting,
    showSizeVote: settledCols !== null && settledRows !== null && viewers > 1,
    status,
  };
}
