/** Keeps the case reads of the screen current from the one change stream. */
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect, useEffectEvent } from "react";

import { openCaseStream } from "../adapters/case-stream";
import { caseKeys } from "../lib/query-options";
import type { CasesPage } from "../types";

/** A list with rows never reads again on its own, so nothing moves under the reader. */
function refreshLists(client: QueryClient) {
  void client.invalidateQueries({ queryKey: caseKeys.newer() });
  void client.invalidateQueries({
    queryKey: caseKeys.lists(),
    predicate: query => {
      const data = query.state.data as { pages?: CasesPage[] } | undefined;
      return data?.pages?.[0]?.cases.length === 0;
    },
  });
}

export function useCaseStream(onChange?: () => void) {
  const client = useQueryClient();
  const changed = useEffectEvent((caseId: string | null) => {
    // The key of one case covers its detail, its pages and its events.
    void client.invalidateQueries({
      queryKey: caseId ? caseKeys.detail(caseId) : caseKeys.details(),
    });
    refreshLists(client);
    onChange?.();
  });
  useEffect(
    () =>
      openCaseStream({
        onChange: change => changed(change.case_id),
        onOpen: () => changed(null),
      }),
    []
  );
}
