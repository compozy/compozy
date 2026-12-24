import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useProfileReadScopeParams } from "@/systems/profiles";
// Import leaves to avoid the session window's dependency on the panel host.
import { SessionApiError } from "@/systems/session/adapters/session-api-errors";
import type { SessionPayload } from "@/systems/session/types";
import { memberReadAdmitted } from "../lib/query-options";
import type { SessionTrace } from "../lib/session-trace";
import {
  loadOlderSessionTrace,
  sessionTraceOptions,
  type SessionTraceRange,
} from "../lib/session-trace-options";
import { usePanelBlockHost } from "./use-panel-block-host";

export interface SessionTraceView {
  /** Changes with the session, computer, profile and range. Use it to reset local view state. */
  key: string;
  /** The loaded turns and calls. It is absent before the first answer and after access ends. */
  trace: SessionTrace | undefined;
  /** True while the first page loads. */
  loading: boolean;
  /** The caller cannot read this session, or it does not exist. */
  unavailable: boolean;
  error: boolean;
  hasOlder: boolean;
  loadingOlder: boolean;
  loadOlder: () => void;
  refresh: () => void;
}

function unavailable(error: unknown) {
  return error instanceof SessionApiError && [401, 403, 404, 410].includes(error.status);
}

/**
 * Reads the trace of one lane. Set `visible` to false for a lane that is not on the screen: it
 * keeps its pages and does not read.
 */
export function useSessionTrace(
  session: SessionPayload,
  { visible = true, ...range }: SessionTraceRange & { visible?: boolean } = {}
): SessionTraceView {
  const client = useQueryClient();
  const host = usePanelBlockHost();
  const computer = useCurrentComputerId();
  const profile = useProfileReadScopeParams();
  const scope = { workspaceId: host.workspaceId, computer, profile };
  const options = sessionTraceOptions(session, scope, range, visible);
  const query = useQuery(options);
  const key = JSON.stringify(options.queryKey);
  const older = useMutation({
    mutationFn: (_key: string) => loadOlderSessionTrace(client, session, scope, range),
  });
  // A page that loads for another session or range says nothing about this one.
  const current = older.variables === key;
  const admitted = memberReadAdmitted(session, scope);
  const gone = !admitted || unavailable(query.error) || (current && unavailable(older.error));
  const trace = gone ? undefined : query.data?.trace;
  const loadingOlder = current && older.isPending;
  return {
    key,
    trace,
    loading: !gone && query.isLoading,
    unavailable: gone,
    error: query.isError || (current && older.isError),
    hasOlder: Boolean(trace?.nextBefore),
    loadingOlder,
    loadOlder: () => {
      if (!loadingOlder && trace?.nextBefore) older.mutate(key);
    },
    refresh: () => {
      if (admitted) void query.refetch();
    },
  };
}
