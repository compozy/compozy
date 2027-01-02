import type { Query, QueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import type { SubagentView } from "../components/subagents/types";
import { sessionKeys } from "./query-keys";
import { patchCachedQuery } from "./session-catalog-patch";

/** The fields that a subagent action changes. The reads hold the daemon's rows or their views. */
export interface CachedSubagent {
  id: string;
  title?: string;
  parent_session_id?: string;
  child_session_id?: string | null;
  origin?: string;
  status?: string;
  archived_at?: string | null;
  failure_seen?: boolean;
  attention_dismissible?: boolean;
  attention_acknowledgeable?: boolean;
  attention_acknowledged?: boolean;
  code_return?: SubagentView["code_return"];
  file_return?: SubagentView["file_return"];
}

/** `branch` is true for the pages of a row's open branch. They leave the archived rows out. */
type SubagentChange = (row: CachedSubagent, branch: boolean) => CachedSubagent | null;
type RowChange = (row: CachedSubagent) => CachedSubagent | null;

/** The daemon's row, as a paged read or a poll holds it, or the view of it. */
type StoredSubagent = Omit<CachedSubagent, "id"> & { id?: string; subagent_id?: string };

/** The daemon's row has its ID in `subagent_id`. The change reads `id`, and the row keeps its form. */
function changedRow(row: StoredSubagent, change: RowChange): StoredSubagent | null {
  if (row.id !== undefined || row.subagent_id === undefined) return change(row as CachedSubagent);
  const current: CachedSubagent = { ...row, id: row.subagent_id };
  const next = change(current);
  if (next === null) return null;
  if (next === current) return row;
  const { id: _id, ...stored } = next;
  return stored;
}

/** The roster has `rows`, its poll has `subagents`, and the paged lists have pages of them. */
function changedSubagentData(data: unknown, change: RowChange): unknown {
  if (typeof data !== "object" || data === null) return data;
  for (const field of ["rows", "subagents"] as const) {
    const rows = (data as Record<string, unknown>)[field];
    if (!Array.isArray(rows)) continue;
    const next = (rows as StoredSubagent[]).flatMap(row => changedRow(row, change) ?? []);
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

function subagentQueries(client: QueryClient, computerId: ComputerId | undefined): Query[] {
  const { all } = sessionKeys.forComputer(computerId);
  // The resource name follows the four segments of the session.
  return client.getQueryCache().findAll({
    queryKey: all,
    predicate: query => SUBAGENT_READS.has(query.queryKey[all.length + 4]),
  });
}

/** Each subagent that the reads of one computer hold, one time. */
export function cachedSubagents(
  client: QueryClient,
  computerId: ComputerId | undefined
): CachedSubagent[] {
  const rows = new Map<string, CachedSubagent>();
  for (const query of subagentQueries(client, computerId)) {
    changedSubagentData(query.state.data, row => {
      rows.set(row.id, row);
      return row;
    });
  }
  return [...rows.values()];
}

/** Changes the subagents of one computer in each cached read. Null removes the row. */
export function patchSubagentReads(
  client: QueryClient,
  computerId: ComputerId | undefined,
  change: SubagentChange
): void {
  for (const query of subagentQueries(client, computerId)) {
    const branch = query.queryKey.at(-1) === "branch";
    patchCachedQuery(client, query, data => changedSubagentData(data, row => change(row, branch)));
  }
}
