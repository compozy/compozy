import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";

import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type { AgentDeliveriesResponse, AgentDeliveriesRead } from "../types";
import { AgentApiError } from "./agent-api";

/** One page of an agent's deliveries. The daemon filters, orders and counts the full list. */
export async function fetchAgentDeliveries(
  name: string,
  { workspace, ...read }: AgentDeliveriesRead,
  cursor: string,
  signal?: AbortSignal
): Promise<AgentDeliveriesResponse> {
  const fallback = m.agent_deliveries_read_failed({ name }, { locale: getLocale() });
  const { data, error, response } = await apiClient.GET("/api/agents/{name}/deliveries", {
    params: {
      path: { name },
      query: { ...read, ...(workspace ? { workspace } : {}), ...(cursor ? { cursor } : {}) },
    },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new AgentApiError(defaultApiErrorMessage(fallback, response, error), response.status);
  }
  return requireResponseData(data, response, fallback);
}
