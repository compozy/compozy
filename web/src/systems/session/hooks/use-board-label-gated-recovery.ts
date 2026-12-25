import { useLocale } from "@compozy/i18n/react";
import { useEffect, useEffectEvent } from "react";
import { hashKey, type QueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import { isValidSessionCatalogPageLabelContract } from "../lib/session-catalog-label-contract";
import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import {
  getLabeledCatalogGateStore,
  labeledCatalogPageHeadHash,
} from "../lib/session-labeled-catalog-gate";
import type { SessionCatalogPageResponse, SessionListFilters } from "../types";

export interface GatedBoardHeadEntry {
  key: string;
  computerId: ComputerId;
  queryHash: string;
  filters: SessionListFilters;
}

export function buildGatedBoardHeads(
  items: readonly {
    key: string;
    computerId: ComputerId;
    filters: SessionListFilters;
    active: boolean;
  }[],
  activeFailed: Readonly<Record<string, unknown>> | ReadonlySet<string>
): GatedBoardHeadEntry[] {
  const gated: GatedBoardHeadEntry[] = [];
  const hasKey = (key: string) =>
    activeFailed instanceof Set ? activeFailed.has(key) : key in activeFailed;
  for (const item of items) {
    if (!item.active || !hasKey(item.key)) continue;
    gated.push({
      key: item.key,
      computerId: item.computerId,
      queryHash: hashKey(
        sessionCatalogPageQueryOptions(item.filters, undefined, item.computerId).queryKey
      ),
      filters: item.filters,
    });
  }
  return gated;
}

/**
 * Observes genuine network completions (`action.type === "success"` with `action.manual !== true`)
 * for gated board head queries so a failed or denied profile recovers cleanly on a fresh valid
 * network head (including byte-identical payloads after same-revision 403 reauthorization), while
 * manual `queryClient.setQueryData` writes, pending fetches, and repeated failures never restore
 * gated rows or counts.
 */
export function useBoardLabelGatedHeadRecovery(options: {
  queryClient: QueryClient | undefined;
  resetKey: string;
  gatedHeads: readonly GatedBoardHeadEntry[];
  restartingHeads?: readonly GatedBoardHeadEntry[];
  onNetworkSuccess: (entry: GatedBoardHeadEntry, data: SessionCatalogPageResponse) => void;
}): void {
  const locale = useLocale();

  const { queryClient, resetKey, gatedHeads, restartingHeads = [], onNetworkSuccess } = options;
  const headsByHash = new Map<string, GatedBoardHeadEntry[]>();
  for (const entry of gatedHeads) {
    const list = headsByHash.get(entry.queryHash);
    if (list) list.push(entry);
    else headsByHash.set(entry.queryHash, [entry]);
  }
  const hasGatedHeads = headsByHash.size > 0;
  const restartingKey = restartingHeads.map(entry => entry.queryHash).join("\u0000");

  const triggerStaleRestarts = useEffectEvent(() => {
    if (!queryClient || restartingHeads.length === 0) return;
    const gateStore = getLabeledCatalogGateStore(queryClient);
    for (const entry of restartingHeads) {
      const gateHash = labeledCatalogPageHeadHash(entry.filters, entry.computerId);
      if (gateHash && gateStore && !gateStore.markRetrying(gateHash)) continue;
      void queryClient.refetchQueries({ predicate: q => q.queryHash === entry.queryHash });
    }
  });

  useEffect(() => {
    if (!restartingKey) return;
    triggerStaleRestarts();
  }, [restartingKey]);

  const handleNetworkSuccess = useEffectEvent(
    (queryHash: string, data: SessionCatalogPageResponse | undefined) => {
      const matches = headsByHash.get(queryHash);
      if (!matches || !data) return;
      const gateStore = getLabeledCatalogGateStore(queryClient);
      for (const match of matches) {
        if (gateStore?.getForFilters(match.filters, match.computerId)?.kind === "denied") continue;
        if (!isValidSessionCatalogPageLabelContract(match.filters, data, undefined, locale))
          continue;
        onNetworkSuccess(match, data);
      }
    }
  );

  useEffect(() => {
    if (!queryClient || !hasGatedHeads) return;
    return queryClient.getQueryCache().subscribe(event => {
      if (
        event.type !== "updated" ||
        event.action.type !== "success" ||
        event.action.manual === true
      ) {
        return;
      }
      handleNetworkSuccess(
        event.query.queryHash,
        event.action.data as SessionCatalogPageResponse | undefined
      );
    });
  }, [queryClient, hasGatedHeads, resetKey]);
}
