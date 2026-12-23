import {
  isFocusSuppressed,
  isMuted,
  terminalInputToastKey,
  type AttentionDeliveryContext,
  type TerminalInputDelivery,
} from "./attention-delivery";
import type { OsAttentionRow, OsTerminalInputAttentionRow } from "./attention-model";

/** The terminal requests that this client has told, or has found open when it started. */
export interface TerminalInputTold {
  /** False until the first current list: what waits then is in the bell, and is not news. */
  started: boolean;
  ids: Set<string>;
}

export function createTerminalInputTold(): TerminalInputTold {
  return { started: false, ids: new Set() };
}

export function terminalInputRows(rows: readonly OsAttentionRow[]): OsTerminalInputAttentionRow[] {
  return rows.flatMap(row => (row.kind === "terminal-input" ? [row] : []));
}

/**
 * The notices for the terminal requests that arrived since the last list, once each. The list is
 * the source because no session edge names a terminal request. A row whose session is still
 * unknown waits, so that the notice can name it. A muted project, and the session
 * or the terminal on screen, count as told without a notice. Only a current list may be passed.
 */
export function takeTerminalInputDeliveries(
  rows: readonly OsTerminalInputAttentionRow[],
  told: TerminalInputTold,
  context: AttentionDeliveryContext
): TerminalInputDelivery[] {
  if (!told.started) {
    told.started = true;
    for (const row of rows) told.ids.add(row.id);
    return [];
  }
  const deliveries: TerminalInputDelivery[] = [];
  for (const row of rows) {
    if (row.ownerPending || told.ids.has(row.id)) continue;
    told.ids.add(row.id);
    if (isMuted(row.workspaceId, context)) continue;
    if (row.sessionId && isFocusSuppressed(row.sessionId, context)) continue;
    if (context.appActive && context.focusedTerminalId === row.terminalId) continue;
    deliveries.push({ kind: "terminal-input", key: terminalInputToastKey(row.id), row });
  }
  return deliveries;
}
