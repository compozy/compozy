import type { Query, QueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import { sessionKeys } from "./query-keys";
import { patchCachedQuery } from "./session-catalog-patch";

/** The fields that a subagent action changes. The reads hold the daemon's rows or their views. */
export interface CachedSubagent {
  id: string;
  title?: string;
  child_session_id?: string | null;
  status?: string;
  archived_at?: string | null;
  failure_seen?: boolean;
  attention_dismissible?: boolean;
  attention_acknowledgeable?: boolean;
  attention_acknowledged?: boolean;
}

type SubagentChange = (row: CachedSubagent) => CachedSubagent | null;

/** The roster has `rows`, its poll has `subagents`, and the paged lists have pages of them. */
function changedSubagentData(data: unknown, change: SubagentChange): unknown {
  if (typeof data !== "object" || data === null) return data;
  for (const field of ["rows", "subagents"] as const) {
    const rows = (data as Record<string, unknown>)[field];
    if (!Array.isArray(rows)) continue;
    const next = (rows as CachedSubagent[]).flatMap(row => change(row) ?? []);
    return next.length !== rows.length || next.some((row, index) => row !== rows[index])
      ? { ...data, [field]: next }
      : data;
  }
  const { pages } = data as { pages?: unknown };
  if (!Array.isArray(pages)) return data;
  const next = pages.map(page => changedSubagentData(page, change));
  return next.some((page, index) => page !== pages[index]) ? { ...data, pages: next } : data;
}

const SUBAGENT_READS: ReadonlySet<unknown> = new Set([
  "subagents",
  "subagent-roster",
  "subagent-roster-poll",
]);

/** Changes the subagents of one computer in each cached read. Null removes the row. */
export function patchSubagentReads(
  client: QueryClient,
  computerId: ComputerId | undefined,
  change: SubagentChange
): void {
  const { all } = sessionKeys.forComputer(computerId);
  // The resource name follows the four segments of the session.
  const isSubagentRead = (query: Query) => SUBAGENT_READS.has(query.queryKey[all.length + 4]);
  for (const query of client.getQueryCache().findAll({ queryKey: all })) {
    if (isSubagentRead(query)) {
      patchCachedQuery(client, query, data => changedSubagentData(data, change));
    }
  }
}
