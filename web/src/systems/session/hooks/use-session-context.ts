import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";

import {
  sessionContextResetOptions,
  sessionUsageOptions,
  sessionUsageTurnsOptions,
} from "../lib/query-options";
import {
  deriveSessionContext,
  retainSessionUsage,
  type RetainedSessionUsage,
} from "../lib/session-context";
import type { SessionState, SessionUsagePayload } from "../types";

/** A window owns the retention lifetime. Transcript content never supplies usage values. */
export function useSessionContext(
  sessionId: string,
  workspaceId: string,
  sessionState?: SessionState,
  options: { enabled?: boolean; poll?: boolean } = {}
) {
  const computerId = useCurrentComputerId();
  const query = useQuery({
    ...sessionUsageOptions(workspaceId, sessionId, sessionState, computerId),
    ...(options.poll === false ? { refetchInterval: false as const } : {}),
    enabled: (options.enabled ?? true) && !!sessionId && !!workspaceId,
  });
  const reset = useQuery(sessionContextResetOptions(workspaceId, sessionId, computerId));
  const identity = `${computerId}/${workspaceId}/${sessionId}/${reset.data ?? 0}`;
  const [retained, setRetained] = useState<{
    identity: string;
    source?: SessionUsagePayload;
    reading: RetainedSessionUsage;
  }>({ identity, reading: {} });
  let current = retained;
  if (retained.identity !== identity || retained.source !== query.data) {
    current = {
      identity,
      source: query.data,
      reading: retainSessionUsage(
        retained.identity === identity ? retained.reading : undefined,
        query.data
      ),
    };
    setRetained(current);
  }
  return {
    usage: current.reading.usage,
    context: deriveSessionContext(current.reading.usage?.context, {
      unavailable: query.isError || query.data?.context.state === "unavailable",
      loading: query.isLoading,
      stopped: sessionState === "stopped",
    }),
  };
}

export function useSessionUsageTurns(
  sessionId: string,
  workspaceId: string,
  sessionState?: SessionState,
  options: { enabled?: boolean; poll?: boolean } = {}
) {
  return useQuery({
    ...sessionUsageTurnsOptions(workspaceId, sessionId, sessionState, useCurrentComputerId()),
    ...(options.poll === false ? { refetchInterval: false as const } : {}),
    enabled: (options.enabled ?? true) && !!sessionId && !!workspaceId,
  });
}
