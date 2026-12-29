import type { QueryClient } from "@tanstack/react-query";

import { credentialKeysFor } from "@/systems/credentials/lib/query-keys";

/** Trailing window for a read of the credential requests on the screen. */
export const CREDENTIAL_REQUESTS_WAKE_MS = 1_000;

/**
 * A request, its decision and its end each change the attention of a session. A dock also shows
 * the requests of subagents, so a change of any session reads again the lists on the screen.
 */
export function createCredentialRequestReconciler(queryClient: QueryClient) {
  const queryKey = credentialKeysFor().requests();
  let timer: ReturnType<typeof setTimeout> | undefined;
  return {
    wake() {
      if (timer !== undefined) return;
      if (queryClient.getQueryCache().findAll({ queryKey, type: "active" }).length === 0) return;
      timer = setTimeout(() => {
        timer = undefined;
        void queryClient.invalidateQueries({ queryKey });
      }, CREDENTIAL_REQUESTS_WAKE_MS);
    },
    close() {
      clearTimeout(timer);
    },
  };
}
