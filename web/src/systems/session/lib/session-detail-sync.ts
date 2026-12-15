import type { QueryClient } from "@tanstack/react-query";

import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { PROFILE_AGGREGATE, profileViewKey } from "@/systems/profiles";
import { USER_SCOPE_SELECTOR } from "@/systems/workspace";

import { sessionKeys } from "./query-keys";
import type { SessionPayload } from "../types";

/**
 * Canonical workspace selector for a session's detail cache entry.
 * Returns `null` for legacy sessions that belong to neither a workspace nor User scope.
 */
export function sessionDetailWorkspaceSelector(
  session: Pick<SessionPayload, "scope" | "workspace_id">
): string | null {
  const workspaceId = session.workspace_id?.trim() ?? "";
  if (workspaceId !== "") return workspaceId;
  return session.scope === "user" ? USER_SCOPE_SELECTOR : null;
}

/**
 * Mirrors a workspace-scoped detail read into the owning profile's `byId` cache entry so a
 * follow-up `sessionScopedDetailOptions` call for the same owner hits cache instead of re-fetching.
 *
 * Security invariant: local reads ONLY populate the session's own `profile_name` key — never
 * another profile and never local `@all` — so foreign-profile deep links still receive 404 on
 * their scoped read and fall through to the owner banner flow.
 */
export function mirrorSessionDetailToScoped(
  client: QueryClient | undefined,
  session: SessionPayload,
  computerId?: ComputerId
): void {
  if (!client) return;
  const scopedComputerId = normalizeComputerId(computerId);
  const keys = sessionKeys.forComputer(scopedComputerId);
  if (isRemoteComputerId(scopedComputerId)) {
    client.setQueryData(keys.byId(session.id, PROFILE_AGGREGATE), session);
    return;
  }
  const ownerProfile = session.profile_name?.trim() ?? "";
  if (ownerProfile === "") return;
  const profileKey = profileViewKey({ kind: "profile", profile: ownerProfile });
  client.setQueryData(keys.byId(session.id, profileKey), session);
}

/**
 * Mirrors a profile-scoped `byId` read into the session's canonical workspace `detail` cache entry
 * so imperative and secondary readers share the same payload without issuing a duplicate fetch.
 */
export function mirrorSessionScopedToDetail(
  client: QueryClient | undefined,
  session: SessionPayload,
  computerId?: ComputerId
): void {
  if (!client) return;
  const scopedComputerId = normalizeComputerId(computerId);
  const keys = sessionKeys.forComputer(scopedComputerId);
  const selector = sessionDetailWorkspaceSelector(session);
  if (selector !== null) {
    client.setQueryData(keys.detail(selector, session.id), session);
  }
  if (session.scope === "user" && (session.workspace_id?.trim() ?? "") === "") {
    const emptyKey = keys.detail("", session.id);
    if (client.getQueryCache().find({ queryKey: emptyKey, exact: true })) {
      client.setQueryData(emptyKey, session);
    }
  }
}
