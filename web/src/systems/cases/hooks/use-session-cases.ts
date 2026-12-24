/** The cases one session worked on. Null while unread, with no case, or on another computer. */
import { useQuery } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { useProfileReadScope } from "@/systems/profiles";

import { sessionCasesOptions } from "../lib/query-options";
import type { CaseSummary } from "../types";

export interface SessionCases {
  first: CaseSummary;
  total: number;
}

export function useSessionCases(
  sessionId: string,
  { enabled = true }: { enabled?: boolean } = {}
): SessionCases | null {
  const { params } = useProfileReadScope();
  // The case screens read this computer only, so a session of another one has no case to open here.
  const remote = isRemoteComputerId(useCurrentComputerId());
  const { data } = useQuery({
    ...sessionCasesOptions(sessionId, params),
    enabled: enabled && !remote,
  });
  const first = data?.cases[0];
  return remote || !data || data.total === 0 || !first ? null : { first, total: data.total };
}
