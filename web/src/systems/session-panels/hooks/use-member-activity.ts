import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useProfileReadScopeParams } from "@/systems/profiles";
// Import leaves to avoid the session window's dependency on the panel host.
import { SessionApiError } from "@/systems/session/adapters/session-api-errors";
import type { SessionPayload } from "@/systems/session/types";
import { memberActivityOptions } from "../lib/query-options";
import { usePanelBlockHost } from "./use-panel-block-host";

function unavailable(error: unknown) {
  return error instanceof SessionApiError && [401, 403, 404, 410].includes(error.status);
}

/** Mounted only for a roster member admitted by the inspector. Never fall back to
 * the by-id all-profiles route when the workspace is missing or has changed. */
export function useMemberActivity(session: SessionPayload) {
  const locale = useLocale();

  const host = usePanelBlockHost();
  const computer = useCurrentComputerId();
  const profile = useProfileReadScopeParams();
  const options = memberActivityOptions(
    session,
    {
      workspaceId: host.workspaceId,
      computer,
      profile,
    },
    locale
  );
  const query = useQuery(options);
  const admitted = options.enabled === true;
  return {
    key: JSON.stringify([options.queryKey, query.data?.epoch, query.data?.generation]),
    unavailable: !admitted || unavailable(query.error),
    error: query.isError,
    fetching: query.isFetching,
    data: admitted && !query.isError ? query.data : undefined,
    refresh: () => void query.refetch(),
  };
}
