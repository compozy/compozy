import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { useContext } from "react";
import { QueryClient, QueryClientContext, useQuery } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

import { ComputersApiError } from "../adapters/computers-api";
import type { AutoResolutionSummary } from "../components/run-on-picker";
import type { ComputerPlacementInput } from "../lib/placement-input";
import { previewReasonText } from "../lib/placement-reason";
import { computerPlacementOptions } from "../lib/query-options";
import type { ComputerPlacementResponse } from "../types";

const NOOP_QUERY_CLIENT = new QueryClient({
  defaultOptions: { queries: { enabled: false, retry: false } },
});

/** Agents start and stop while the dialog is open, so the preview reads again. */
const PLACEMENT_REFETCH_MS = 10_000;

export interface ComputerPlacementState {
  /** True until the first answer for this request. */
  isLoading: boolean;
  /** The computer that Auto selects and the reason of that choice. */
  resolution: AutoResolutionSummary | null;
  /** The answer, with the candidates and the project ID on the selected computer. */
  placement: ComputerPlacementResponse | null;
  /** True when the daemon says that no computer can run the session, or no project is selected. */
  noEligible: boolean;
  /** The state of each computer when none can run the session, by computer ID. */
  reasons: Record<string, string> | undefined;
  /** Another failure. The daemon did not say which computer it selects. */
  error: string | null;
}

const IDLE: ComputerPlacementState = {
  isLoading: false,
  resolution: null,
  placement: null,
  noEligible: false,
  reasons: undefined,
  error: null,
};

/**
 * Previews the computer that `Auto` selects for a session draft. The daemon makes the choice. Pass
 * the same input to the create, so the create asks the same question.
 */
export function useComputerPlacement(
  input: ComputerPlacementInput & { enabled: boolean }
): ComputerPlacementState {
  const locale = useLocale();

  const contextClient = useContext(QueryClientContext);
  const queryClient = contextClient ?? NOOP_QUERY_CLIENT;
  const active = input.enabled && contextClient !== undefined && input.workspace.trim() !== "";

  const query = useQuery(
    {
      ...computerPlacementOptions(input, active),
      refetchInterval: active ? PLACEMENT_REFETCH_MS : false,
    },
    queryClient
  );

  if (!input.enabled) return IDLE;
  if (input.workspace.trim() === "") return { ...IDLE, noEligible: true };
  // A failed read keeps the last answer in the cache. That answer is not the current choice.
  if (query.error) {
    if (query.error instanceof ComputersApiError && query.error.code === "no_eligible_computer") {
      return { ...IDLE, noEligible: true, reasons: query.error.details };
    }
    return { ...IDLE, error: query.error.message };
  }
  if (!query.data) return { ...IDLE, isLoading: true };

  return {
    ...IDLE,
    resolution: {
      computerId: query.data.computer_id,
      computerName:
        query.data.computer_id === LOCAL_COMPUTER_ID
          ? m.computers_this_computer({}, { locale })
          : query.data.name,
      reason: previewReasonText(query.data, locale),
    },
    placement: query.data,
  };
}
