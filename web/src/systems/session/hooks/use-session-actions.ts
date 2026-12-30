import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { useIsMutating, useMutation, useQueryClient } from "@tanstack/react-query";

import {
  archiveSession,
  archiveSessionTree,
  createSession,
  type CreateSessionParams,
  renameSession,
  stopSession,
  unarchiveSession,
} from "../adapters/session-api";

export {
  useClearSessionConversation,
  useRepairSession,
  type RepairSessionParams,
} from "./use-session-maintenance-actions";
export {
  useDeleteSession,
  useSessionDeletedByOperator,
  useSessionDeletionPending,
  type DeleteSessionParams,
} from "./use-session-deletion";

import { sessionKeys } from "../lib/query-keys";
import { withSessionComputer } from "../lib/session-row-ref";
import {
  invalidateSessionMutationQueries,
  invalidateWorkspaceSessionCatalog,
} from "../lib/session-query-invalidation";
import { settleSessionChange } from "../lib/session-change-settle";
import { settleSessionDeparture } from "../lib/session-departure-settle";
import { settleStoppedSession } from "../lib/session-stop-settle";
import { startSessionDeparture } from "../stores/session-departures-store";
import type { SessionPayload } from "../types";
import {
  useActiveWorkspace,
  workspaceBadgeIdentity,
  workspaceKeys,
  type WorkspacePayload,
} from "@/systems/workspace";
import { useProfileReadScope } from "@/systems/profiles";
import { sessionStartedToast } from "../lib/session-create-target";
import {
  isAutoComputerId,
  isRemoteComputerId,
  normalizeComputerId,
  type ComputerId,
} from "@/lib/computer-scope";
import { notifyUser } from "@/lib/user-feedback";
import { requireWorkspace } from "./session-action-workspace";
import type { SessionProcessPolicy } from "../adapters/session-processes-api";

/** A captured session without a project belongs to User, unlike an absent UI selection. */
function sessionOwnerWorkspace(workspaceId: string | null | undefined, locale: Locale): string {
  return requireWorkspace(workspaceId ?? "", locale);
}

export type SessionActionTarget = Pick<SessionPayload, "id" | "workspace_id" | "profile_name"> & {
  computerId?: ComputerId;
};

export interface RenameSessionParams extends SessionActionTarget {
  name: string;
}

/** Renames the supplied row and invalidates its owning workspace after settlement. */
export function useRenameSession() {
  const locale = useLocale();

  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ id, workspace_id, profile_name, name, computerId }: RenameSessionParams) =>
      isRemoteComputerId(computerId)
        ? renameSession(
            sessionOwnerWorkspace(workspace_id, locale),
            id,
            profile_name,
            { name },
            undefined,
            computerId
          )
        : renameSession(sessionOwnerWorkspace(workspace_id, locale), id, profile_name, { name }),
    onSuccess: async (renamed, { id, workspace_id, computerId }) => {
      const queryKey = sessionKeys
        .forComputer(computerId)
        .detail(sessionOwnerWorkspace(renamed.workspace_id, locale), renamed.id);
      // A first load that runs now would discard the answer when it stops.
      await queryClient.cancelQueries({ queryKey, exact: true });
      queryClient.setQueryData(queryKey, withSessionComputer(renamed, computerId));
      await settleSessionChange(
        queryClient,
        { workspaceId: sessionOwnerWorkspace(workspace_id, locale), sessionIds: [id], computerId },
        session => ({ ...session, name: renamed.name })
      );
    },
    onError: (_error, { id, workspace_id, computerId }) => {
      void invalidateSessionMutationQueries(
        queryClient,
        sessionOwnerWorkspace(workspace_id, locale),
        id,
        computerId
      );
    },
  });
}

/** A create request plus the profile and target computer that own it. */
export type CreateSessionVariables = CreateSessionParams & {
  profile?: string;
  computerId?: ComputerId;
};

export function useCreateSession() {
  const locale = useLocale();

  const queryClient = useQueryClient();
  // The default owner is the acting profile — the Profile picker overrides it
  // under the aggregate (ADR-003).
  const { aggregate, destination } = useProfileReadScope();
  const { breadthMode, registeredWorkspaces } = useActiveWorkspace();

  return useMutation({
    mutationFn: ({ profile, computerId, ...params }: CreateSessionVariables) =>
      computerId && !isAutoComputerId(computerId)
        ? createSession(
            params,
            isRemoteComputerId(computerId) ? profile : (profile ?? destination),
            undefined,
            computerId
          )
        : createSession(params, profile ?? destination),
    onSuccess: (session, variables) => {
      const scopedComputerId = normalizeComputerId(
        session.computer_id ??
          (isAutoComputerId(variables.computer) ? undefined : variables.computerId)
      );
      const keys = sessionKeys.forComputer(scopedComputerId);
      // Only while an axis is aggregated: a scoped view already shows where the
      // session is, so announcing it there would be noise. Here it is the
      // guardrail that makes a misfile visible immediately (ADR-003).
      if (aggregate || breadthMode === "all") {
        const workspaces = isRemoteComputerId(scopedComputerId)
          ? (queryClient.getQueryData<WorkspacePayload[]>(
              workspaceKeys.forComputer(scopedComputerId).list()
            ) ?? [])
          : registeredWorkspaces;
        const projectLabel = workspaceBadgeIdentity(
          session.workspace_id,
          new Map(workspaces.map(workspace => [workspace.id, workspace.name])),
          locale
        ).name;
        notifyUser({
          message: sessionStartedToast(projectLabel, session.profile_name, locale),
          tone: "success",
        });
      }
      // A User session reads and lists through `@user`.
      const workspaceId = requireWorkspace(session.workspace_id ?? "", locale);
      queryClient.setQueryData(
        keys.detail(workspaceId, session.id),
        withSessionComputer(session, scopedComputerId)
      );
      void queryClient.invalidateQueries({ queryKey: keys.detail(workspaceId, session.id) });
      if (scopedComputerId === "local") {
        void invalidateWorkspaceSessionCatalog(queryClient, workspaceId);
      } else {
        void queryClient.invalidateQueries({ queryKey: keys.workspaceLists(workspaceId) });
        void queryClient.invalidateQueries({ queryKey: keys.workspaceLists("") });
      }
    },
  });
}

export interface StopSessionParams extends SessionActionTarget {
  includeChildren?: boolean;
  /** Wait for the settled outcome instead of the 202 acceptance. */
  wait?: boolean;
  /** Stop or keep the processes the session left running; omitted keeps them. */
  processes?: SessionProcessPolicy;
}

/** Stops the captured session in its owner scope and refreshes owner and aggregate reads. */
export function useStopSession() {
  const locale = useLocale();

  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({
      id,
      workspace_id,
      profile_name,
      wait,
      includeChildren,
      processes,
      computerId,
    }: StopSessionParams) => {
      const options = {
        wait,
        ...(includeChildren ? { includeChildren } : {}),
        ...(processes ? { processes } : {}),
      };
      return isRemoteComputerId(computerId)
        ? stopSession(
            sessionOwnerWorkspace(workspace_id, locale),
            id,
            profile_name,
            options,
            computerId
          )
        : stopSession(sessionOwnerWorkspace(workspace_id, locale), id, profile_name, options);
    },
    onSuccess: (result, { id, workspace_id, computerId, includeChildren }) =>
      settleStoppedSession(
        queryClient,
        { workspaceId: sessionOwnerWorkspace(workspace_id, locale), sessionIds: [id], computerId },
        result,
        includeChildren
      ),
    onError: (_error, { id, workspace_id, computerId }) => {
      void invalidateSessionMutationQueries(
        queryClient,
        sessionOwnerWorkspace(workspace_id, locale),
        id,
        computerId
      );
    },
  });
}

/** Catalog delivery can precede the archive response; keep only its request owner mounted. */
export function useSessionArchivePending(requestOwnerId: string): boolean {
  return (
    useIsMutating({
      mutationKey: sessionKeys.archives(),
      predicate: mutation => mutation.meta?.requestOwnerId === requestOwnerId,
    }) > 0
  );
}

export interface ArchiveSessionParams extends SessionActionTarget {
  /** Stop a live session through the daemon's normal stop path before archiving it. */
  stop?: boolean;
  /** Stop or keep the processes the session left running; omitted keeps them. */
  processes?: SessionProcessPolicy;
  /** The children known when asked; present opts into archiving the daemon's current tree. */
  descendants?: readonly SessionPayload[];
}

/** Archives the supplied row without depending on the currently selected workspace. */
export function useArchiveSession(options: { requestOwnerId?: string } = {}) {
  const locale = useLocale();

  const queryClient = useQueryClient();

  return useMutation({
    mutationKey: sessionKeys.archives(),
    meta: { requestOwnerId: options.requestOwnerId },
    mutationFn: ({
      id,
      workspace_id,
      profile_name,
      stop,
      processes,
      descendants,
      computerId,
    }: ArchiveSessionParams) => {
      const workspace = sessionOwnerWorkspace(workspace_id, locale);
      const remote = isRemoteComputerId(computerId);
      const stops = stop ?? false;
      if (descendants) {
        return remote
          ? archiveSessionTree(workspace, id, profile_name, undefined, stops, processes, computerId)
          : archiveSessionTree(workspace, id, profile_name, undefined, stops, processes);
      }
      if (remote) {
        return archiveSession(workspace, id, profile_name, undefined, stops, processes, computerId);
      }
      return processes
        ? archiveSession(workspace, id, profile_name, undefined, stops, processes)
        : archiveSession(workspace, id, profile_name, undefined, stops);
    },
    onMutate: ({ id, descendants, computerId }) =>
      startSessionDeparture("archive", [{ id }, ...(descendants ?? [])], computerId),
    onSettled: (_data, error, { id, workspace_id, descendants, computerId }, release) =>
      settleSessionDeparture(
        queryClient,
        {
          workspaceId: sessionOwnerWorkspace(workspace_id, locale),
          sessionIds: [id, ...(descendants ?? []).map(descendant => descendant.id)],
          computerId,
        },
        error,
        release
      ),
  });
}

/** Restores the supplied row and refreshes the catalog in its owning workspace. */
export function useUnarchiveSession() {
  const locale = useLocale();

  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ id, workspace_id, profile_name, computerId }: SessionActionTarget) =>
      isRemoteComputerId(computerId)
        ? unarchiveSession(
            sessionOwnerWorkspace(workspace_id, locale),
            id,
            profile_name,
            undefined,
            computerId
          )
        : unarchiveSession(sessionOwnerWorkspace(workspace_id, locale), id, profile_name),
    onMutate: ({ id, computerId }) => startSessionDeparture("unarchive", [{ id }], computerId),
    onSettled: (confirmed, error, { id, workspace_id, computerId }, release) =>
      settleSessionDeparture(
        queryClient,
        {
          workspaceId: sessionOwnerWorkspace(workspace_id, locale),
          sessionIds: [id],
          computerId,
          confirmed,
        },
        error,
        release
      ),
  });
}
