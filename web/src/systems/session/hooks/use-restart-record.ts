import type { AgentEventPayload } from "@compozy/client-core";
import { type RestartRecord, restartRecord } from "@compozy/client-core/transcript";
import { use } from "react";

import { SessionRestartOutcomesContext } from "../lib/session-turn-outcomes-context-value";

/**
 * The record of one interrupted turn. Its outcome can be in a later message of the thread, and
 * that outcome wins over the events of this message.
 */
export function useRestartRecord(events: readonly AgentEventPayload[]): RestartRecord | null {
  const outcomes = use(SessionRestartOutcomesContext);
  const record = restartRecord(events);
  const outcome = record?.turnId ? outcomes?.get(record.turnId) : undefined;
  return record && outcome ? { ...record, outcome } : record;
}
