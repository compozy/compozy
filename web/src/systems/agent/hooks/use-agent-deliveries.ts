import { useLocale } from "@compozy/i18n/react";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { useProfileReadScope } from "@/systems/profiles";

import {
  agentDeliveriesCountOptions,
  agentDeliveriesOptions,
  type DeliveryFilters,
  type DeliveryProof,
  type DeliveryScope,
} from "../lib/agent-deliveries-query";
import type { AgentDelivery } from "../types";
import { useAgentWindowScope } from "./use-agent-window-scope";

const EVERYTHING: DeliveryFilters = { kind: "all", period: "all" };

export interface DeliveryGroup {
  rows: readonly AgentDelivery[];
  /** From the daemon, for the full group. `null` until the first page arrives. */
  total: number | null;
  loading: boolean;
  /** The last read failed. Rows read before it stay on screen. */
  failed: boolean;
  retry: () => void;
  hasMore: boolean;
  loadingMore: boolean;
  loadMore: () => void;
  /** The daemon's words for a file that it cannot check. */
  unavailable: string;
  /** The first day that files are listed from. */
  filesSince: string;
}

/** The deliveries of an agent belong to one profile, and to the project of the window. */
function useDeliveryScope() {
  const { destination } = useProfileReadScope();
  const { scope, workspace } = useAgentWindowScope();
  const where: DeliveryScope = { workspace, profile: destination };
  return { where, settled: scope !== null };
}

function useDeliveryGroup(
  name: string,
  proof: DeliveryProof,
  filters: DeliveryFilters
): DeliveryGroup {
  const locale = useLocale();
  const { where, settled } = useDeliveryScope();
  const query = useInfiniteQuery({
    ...agentDeliveriesOptions(name, where, proof, filters, locale),
    enabled: settled,
  });
  const first = query.data?.pages[0];
  return {
    rows: query.data?.pages.flatMap(page => page.items) ?? [],
    total: first ? first.total : null,
    loading: query.isPending,
    failed: query.isError,
    retry: () => void (query.isFetchNextPageError ? query.fetchNextPage() : query.refetch()),
    hasMore: query.hasNextPage,
    loadingMore: query.isFetchingNextPage,
    loadMore: () => void query.fetchNextPage(),
    unavailable: first?.labels.unavailable ?? "",
    filesSince: first?.files_since ?? "",
  };
}

export function useAgentDeliveries(name: string) {
  const [filters, setFilters] = useState(EVERYTHING);
  const confirmed = useDeliveryGroup(name, "proven", filters);
  const stated = useDeliveryGroup(name, "declared", filters);
  return {
    filters,
    filtered: filters.kind !== "all" || filters.period !== "all",
    change: (next: Partial<DeliveryFilters>) => setFilters(current => ({ ...current, ...next })),
    clear: () => setFilters(EVERYTHING),
    confirmed,
    stated,
    filesSince: confirmed.filesSince || stated.filesSince,
    empty: confirmed.total === 0 && stated.total === 0 && !confirmed.failed && !stated.failed,
  };
}

/** How many deliveries the agent has in the scope of the window. `null` while it is not known. */
export function useAgentDeliveriesCount(name: string) {
  const { where, settled } = useDeliveryScope();
  const { data } = useQuery({ ...agentDeliveriesCountOptions(name, where), enabled: settled });
  return data?.total ?? null;
}
