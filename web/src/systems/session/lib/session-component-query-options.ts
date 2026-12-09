import type { ComputerId } from "@/lib/computer-scope";
import { queryOptions } from "@tanstack/react-query";

import { fetchSessionComponentLibrary } from "../adapters/session-component-api";
import { sessionKeys } from "./query-keys";
import { toOpenUILibrary } from "./session-openui";

/**
 * The component library `openui` fences of a session parse against. It changes only when an
 * extension is enabled, disabled, or updated, so one read serves every fence on screen.
 */
export function sessionComponentLibraryOptions(
  workspaceId: string,
  sessionId: string,
  profile: string,
  options: { enabled?: boolean; computerId?: ComputerId } = {}
) {
  return queryOptions({
    queryKey: sessionKeys
      .forComputer(options.computerId)
      .componentLibrary(workspaceId, sessionId, profile),
    queryFn: ({ signal }) =>
      fetchSessionComponentLibrary(sessionId, profile || undefined, signal, options.computerId),
    select: toOpenUILibrary,
    staleTime: 60_000,
    retry: false,
    enabled: (options.enabled ?? true) && sessionId.trim() !== "",
  });
}
