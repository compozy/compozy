import type { Locale } from "@compozy/i18n";
import { infiniteQueryOptions, queryOptions } from "@tanstack/react-query";

import { fetchAgentDeliveries } from "../adapters/agent-deliveries-api";
import type { AgentDeliveriesRead } from "../types";
import { agentKeys } from "./query-keys";

const PAGE = 50;

export const DELIVERY_KINDS = ["all", "report", "file", "pull_request"] as const;
export type DeliveryKind = (typeof DELIVERY_KINDS)[number];

export const DELIVERY_PERIODS = ["7d", "30d", "all"] as const;
export type DeliveryPeriod = (typeof DELIVERY_PERIODS)[number];

export type DeliveryProof = "proven" | "declared";

/** Where the list is read: one profile, and one project or each project of it. */
export interface DeliveryScope {
  workspace: string | null;
  profile: string;
}

export interface DeliveryFilters {
  kind: DeliveryKind;
  period: DeliveryPeriod;
}

/** The pages of one group. Each filter goes to the daemon, so its count is of the full group. */
export function agentDeliveriesOptions(
  name: string,
  scope: DeliveryScope,
  proof: DeliveryProof,
  { kind, period }: DeliveryFilters,
  locale: Locale
) {
  const read: AgentDeliveriesRead = {
    ...scope,
    proof,
    since: period,
    locale,
    limit: PAGE,
    ...(kind === "all" ? {} : { kind }),
  };
  return infiniteQueryOptions({
    queryKey: agentKeys.deliveryList(name, read),
    queryFn: ({ pageParam, signal }) => fetchAgentDeliveries(name, read, pageParam, signal),
    initialPageParam: "",
    getNextPageParam: page => page.next_cursor || undefined,
    staleTime: 15_000,
  });
}

/** Only the counts of everything that the agent delivered, for the link to the list. */
export function agentDeliveriesCountOptions(name: string, scope: DeliveryScope) {
  const read: AgentDeliveriesRead = { ...scope, limit: 1 };
  return queryOptions({
    queryKey: agentKeys.deliveryCount(name, read),
    queryFn: ({ signal }) => fetchAgentDeliveries(name, read, "", signal),
    staleTime: 30_000,
  });
}
