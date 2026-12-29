import type { ComputerId } from "@/lib/computer-scope";
import { queryOptions } from "@tanstack/react-query";

import {
  fetchComponentToolApproval,
  fetchSessionComponentActions,
  fetchSessionComponentLibrary,
} from "../adapters/session-component-api";
import type { HeldActionScope } from "../adapters/held-actions-api";
import { componentApprovalSettling } from "./component-actions";
import { SESSION_LIVE_REFETCH_INTERVAL_MS } from "./session-stream-liveness";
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

/**
 * The host-run actions the daemon allows now on one persisted component block. It changes when
 * the session is archived, the extension is disabled, or its grants change, so a short stale
 * time keeps the card honest without a read per render.
 */
export function sessionComponentActionsOptions(
  workspaceId: string,
  sessionId: string,
  profile: string,
  blockId: string,
  options: { enabled?: boolean; computerId?: ComputerId } = {}
) {
  return queryOptions({
    queryKey: sessionKeys
      .forComputer(options.computerId)
      .componentActions(workspaceId, sessionId, profile, blockId),
    queryFn: ({ signal }) =>
      fetchSessionComponentActions(
        sessionId,
        blockId,
        profile || undefined,
        signal,
        options.computerId
      ),
    staleTime: 30_000,
    retry: false,
    enabled: (options.enabled ?? true) && sessionId.trim() !== "" && blockId.trim() !== "",
  });
}

/** A component tool approval, polled until it is decided and its tool has finished. */
export function sessionComponentApprovalOptions(
  workspaceId: string,
  sessionId: string,
  profile: string,
  approvalId: string,
  computerId?: ComputerId
) {
  return queryOptions({
    queryKey: sessionKeys
      .forComputer(computerId)
      .componentApproval(workspaceId, sessionId, profile, approvalId),
    queryFn: ({ signal }) =>
      fetchComponentToolApproval(approvalId, profile || undefined, signal, computerId),
    refetchInterval: query => {
      if (query.state.data?.execution_status === "uncertain" && query.state.data.instance_id)
        return SESSION_LIVE_REFETCH_INTERVAL_MS;
      return componentApprovalSettling(query.state.data) ? 1_000 : false;
    },
    retry: false,
  });
}

/** Held actions share the status endpoint and query identity with component actions. */
export function heldReceiptOptions(scope: HeldActionScope, id: string) {
  return sessionComponentApprovalOptions(
    scope.workspaceId,
    scope.sessionId,
    scope.profile,
    id,
    scope.computerId
  );
}
