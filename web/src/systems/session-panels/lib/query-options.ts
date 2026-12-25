import { queryOptions } from "@tanstack/react-query";

import {
  computerQueryKey,
  isRemoteComputerId,
  normalizeComputerId,
  type ComputerId,
} from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { SessionPayload } from "@/systems/session/types";
import { listSessionPanels, type PanelScope } from "../adapters/session-panels-api";
import type { PanelDescriptor } from "../types";

/**
 * Badges and health live in daemon memory with no push channel, so the session window reads the
 * panel list again on this interval while it shows the session.
 */
export const SESSION_PANELS_REFETCH_MS = 10_000;

const SESSION_PANELS_KEY = ["session-panels"] as const;

/** Local panel lists keep the plain key; a remote computer's lists carry its scope (ADR-004). */
export const sessionPanelKeys = {
  all: SESSION_PANELS_KEY,
  forComputer: (computerId?: ComputerId) =>
    isRemoteComputerId(computerId)
      ? computerQueryKey(computerId, ...SESSION_PANELS_KEY)
      : SESSION_PANELS_KEY,
  list: (scope: PanelScope) =>
    [
      ...sessionPanelKeys.forComputer(scope.computerId),
      scope.workspaceId,
      scope.sessionId,
      scope.profile ?? "",
    ] as const,
};

export function sessionPanelsOptions(scope: PanelScope, enabled = true, liveEnabled = true) {
  return queryOptions({
    queryKey: sessionPanelKeys.list(scope),
    queryFn: ({ signal }) => listSessionPanels(scope, signal),
    enabled: enabled && scope.workspaceId !== "" && scope.sessionId !== "",
    refetchInterval: liveEnabled ? SESSION_PANELS_REFETCH_MS : false,
    refetchOnWindowFocus: false,
    staleTime: 5_000,
    retry: false,
    select: data => sortedPanels(data.panels),
  });
}

/** Head order (ADR-011 decision 4): extension name, then panel id. */
export function sortedPanels(panels: readonly PanelDescriptor[]): PanelDescriptor[] {
  return [...panels].sort(
    (left, right) =>
      left.extension.localeCompare(right.extension) || left.id.localeCompare(right.id)
  );
}

/** The place that asks for a member session: its workspace, computer and profile. */
export interface MemberReadScope {
  workspaceId?: string;
  computer: ComputerId;
  profile: ProfileScopeParams;
}

/** Only a verified workspace can use this route. A blank workspace would read across profiles. */
export function memberReadAdmitted(
  session: SessionPayload,
  { computer, profile, workspaceId }: MemberReadScope
): boolean {
  const workspace = session.workspace_id?.trim() ?? "";
  return (
    Boolean(workspace && workspace === workspaceId && session.id.trim()) &&
    normalizeComputerId(session.computerId) === computer &&
    (isRemoteComputerId(computer) ||
      profile.all_profiles === true ||
      profile.profile === session.profile_name)
  );
}
