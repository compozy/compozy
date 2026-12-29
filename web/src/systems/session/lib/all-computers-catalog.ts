/** Which catalog reads give every session of a computer, and what became of them. */
import type { QueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { SessionLabelSourcesModel } from "../hooks/use-session-label-sources";
import type { SessionListFilters, SessionPayload } from "../types";
import {
  activityMs,
  FINISHED_SESSION_LIMIT,
  isFinishedSession,
  type SessionCatalogAllPages,
} from "./session-catalog-all-pages";
import { SESSION_BOARD_COLUMN_IDS } from "./session-board-contract";
import { boardFilterSpecsForSource } from "./session-board-multi-specs";
import type { SessionLabelViewState } from "./session-labels-types";
import { sessionListShelfFilters } from "./session-list-shelf";
import { readCachedOfflineRowsForComputer } from "./session-offline-catalog";

export type ComputerCatalogState = "loading" | "ready" | "failed";

/** A child session and a subagent are sessions of their computer too. */
export const EVERY_SESSION = { children: "include", subagents: "include" } as const;

/** One read of one computer. A label filter needs one read for each profile. */
export interface ComputerCatalogRead {
  computerId: ComputerId;
  filters: SessionListFilters;
  enabled: boolean;
}

/** The part of a query result that the state of a computer needs. */
export interface ComputerCatalogResult {
  data: SessionCatalogAllPages | undefined;
  isError: boolean;
}

/** False for a remote computer without a link. This computer always answers. */
export function answersNow({ isLocal, computer }: ComputerSessionsSource): boolean {
  return isLocal || !("status" in computer) || computer.status === "connected";
}

export function computerCatalogReads({
  sources,
  scope,
  lens,
  showAutomation,
  filterParams,
  labels,
}: {
  sources: readonly ComputerSessionsSource[];
  scope: DataScope;
  lens: ProfileScopeParams;
  showAutomation: boolean;
  /** The Filter and the search of the window, as query parameters. */
  filterParams: SessionListFilters;
  /** Null when no label filter is on. */
  labels: { view: SessionLabelViewState; sources: SessionLabelSourcesModel } | null;
}): ComputerCatalogRead[] {
  const shared: SessionListFilters = {
    ...sessionListShelfFilters("active", showAutomation),
    ...EVERY_SESSION,
    ...filterParams,
  };
  // The order and the columns of the board are not filters.
  const view = labels && { ...labels.view, sortGroup: null, groupBy: null, columnGroup: null };
  return sources.flatMap(source =>
    boardFilterSpecsForSource(
      source,
      scope,
      shared,
      lens,
      view ?? undefined,
      labels?.sources
    ).flatMap(({ filters, emptyRemoteMatch }) =>
      emptyRemoteMatch
        ? []
        : [
            {
              computerId: source.key,
              filters,
              enabled: answersNow(source) && source.read !== "denied",
            },
          ]
    )
  );
}

function labelReadsState(
  computerId: ComputerId,
  labels: SessionLabelSourcesModel
): ComputerCatalogState {
  const catalogs = labels.sources.filter(catalog => catalog.computerId === computerId);
  if (catalogs.some(({ status }) => status === "loading")) return "loading";
  if (catalogs.length === 0 && labels.isLoading) return "loading";
  const failed = catalogs.some(({ status }) => status === "error" || status === "forbidden");
  return failed ? "failed" : "ready";
}

/** `labels` is null when no label filter is on. `results` are the reads of this computer. */
export function computerCatalogState(
  source: ComputerSessionsSource,
  results: readonly ComputerCatalogResult[],
  labels: SessionLabelSourcesModel | null
): ComputerCatalogState {
  if (!answersNow(source)) return "ready";
  if (source.read === "denied" || results.some(({ isError }) => isError)) return "failed";
  if (results.some(({ data }) => data === undefined)) return "loading";
  if (labels) {
    const state = labelReadsState(source.key, labels);
    if (state !== "ready") return state;
  }
  if (results.length > 0) return "ready";
  // No read: the focused project is not on this computer, or its projects did not come yet.
  if (source.read === "failed") return "failed";
  return source.read === "connecting" ? "loading" : "ready";
}

/**
 * The sessions that a view shows for one computer. The limit of the finished ones belongs to the
 * computer, so it applies after all of its reads are together. A read can also grow above the limit
 * while sessions finish. `rows` come from `results`, or from older reads when it has no link.
 */
export function limitFinishedSessions(
  rows: readonly SessionPayload[],
  results: readonly ComputerCatalogResult[]
): { sessions: readonly SessionPayload[]; finishedBeyondLimit: number } {
  const finished = rows.filter(isFinishedSession);
  const matching = results.reduce(
    (sum, { data }) =>
      data ? sum + data.sessions.filter(isFinishedSession).length + data.finishedBeyondLimit : sum,
    0
  );
  const total = Math.max(finished.length, matching);
  if (finished.length <= FINISHED_SESSION_LIMIT) {
    return { sessions: rows, finishedBeyondLimit: total - finished.length };
  }
  const newestFirst = [...finished].sort((left, right) => activityMs(right) - activityMs(left));
  const dropped = new Set(newestFirst.slice(FINISHED_SESSION_LIMIT));
  return {
    sessions: rows.filter(row => !dropped.has(row)),
    finishedBeyondLimit: total - FINISHED_SESSION_LIMIT,
  };
}

/** The last known sessions of a computer without a link, from every view that read them. */
export function lastKnownSessions(
  client: QueryClient,
  reads: readonly ComputerCatalogRead[]
): readonly SessionPayload[] {
  const rows = new Map<string, SessionPayload>();
  for (const { computerId, filters } of reads) {
    const wanted = [
      filters,
      ...SESSION_BOARD_COLUMN_IDS.map(column => ({ ...filters, board_column: [column] })),
    ];
    for (const one of wanted) {
      for (const row of readCachedOfflineRowsForComputer(client, computerId, one)) {
        if (!rows.has(row.id)) rows.set(row.id, row);
      }
    }
  }
  return [...rows.values()];
}
