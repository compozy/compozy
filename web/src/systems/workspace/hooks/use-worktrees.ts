import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/workspace";
import {
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
  type QueryClient,
} from "@tanstack/react-query";

import {
  adoptWorktree,
  cancelWorktreeCreate,
  createWorktree,
  dismissWorktree,
  removeWorktree,
  type AdoptWorktreeParams,
  type CreateWorktreeParams,
} from "../adapters/worktree-api";
import { activeWorkspaceStore } from "../stores/active-workspace-store";
import { workspaceKeys } from "../lib/query-keys";
import {
  isWorktreeListGone,
  worktreesAggregateOptions,
  worktreesListOptions,
} from "../lib/query-options";
import { reconcileWorktreeList, removeWorktreeFromList } from "../lib/worktree-list-reconciliation";
import type { WorktreeListingByWorkspace } from "../lib/workspace-tree";
import { describeBranchOutcome } from "../lib/worktree-branch-outcome";
import type { WorktreeBranchOutcome, WorktreePayload, WorktreesResponse } from "../types";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { notifyUser } from "@/lib/user-feedback";
import { useWorkspaces } from "./use-workspaces";
import { createdInProfileToast, useProfileReadScope } from "@/systems/profiles";

interface UseWorktreesOptions {
  enabled?: boolean;
  computerId?: ComputerId;
}

/**
 * The catalog as listings read it. Its refresh time matters only to a listing
 * parked on a gone root, which a later observation re-enables; otherwise the
 * caller re-renders only when the catalog data changes, not on every poll.
 */
function useListingCatalog(workspaceIDs: readonly string[], computerId?: ComputerId) {
  const queryClient = useQueryClient();
  const keys = workspaceKeys.forComputer(computerId);
  return useWorkspaces({
    computerId,
    notifyOnChangeProps: () =>
      workspaceIDs.some(id =>
        isWorktreeListGone(queryClient.getQueryState(keys.worktrees(id))?.error)
      )
        ? ["data", "dataUpdatedAt"]
        : ["data"],
  });
}

/** One workspace's worktree listing, gated on the catalog's view of its root. */
export function useWorktrees(workspaceID: string | null, options: UseWorktreesOptions = {}) {
  const catalog = useListingCatalog(workspaceID === null ? [] : [workspaceID], options.computerId);
  const workspace = catalog.data?.find(item => item.id === workspaceID);
  return useQuery(
    worktreesListOptions(
      workspaceID ?? "",
      options.enabled ?? true,
      workspace
        ? { rootMissing: workspace.root_missing === true, observedAt: catalog.dataUpdatedAt }
        : undefined,
      options.computerId
    )
  );
}

/** Every project's worktrees in one store read (All projects), narrowed by the Project filter. */
export function useWorktreeAggregate(
  workspaceIDs: readonly string[] = [],
  options: UseWorktreesOptions = {}
) {
  return useQuery(worktreesAggregateOptions(workspaceIDs, options.enabled ?? true));
}

/**
 * Server-scoped listings for every authorized workspace, keyed by workspace id.
 * Each entry is its own query under the canonical `workspaceKeys.worktrees(id)`,
 * so a catalog frame invalidates exactly one workspace and nothing is ever
 * filtered across workspaces client-side.
 *
 * The nav surfaces render all workspaces, so loading only the active one would
 * silently drop every other workspace's worktrees from the tree.
 */
export function useWorktreeListings(
  workspaces: ReadonlyArray<{ id: string }>,
  options: UseWorktreesOptions = {}
): WorktreeListingByWorkspace {
  const enabled = options.enabled ?? true;
  const workspaceIds: string[] = [];
  for (const workspace of workspaces) {
    if (workspace.id.trim() !== "") workspaceIds.push(workspace.id);
  }
  const catalog = useListingCatalog(workspaceIds);

  return useQueries({
    queries: workspaceIds.map(id => {
      const workspace = catalog.data?.find(item => item.id === id);
      return worktreesListOptions(
        id,
        enabled,
        workspace
          ? { rootMissing: workspace.root_missing === true, observedAt: catalog.dataUpdatedAt }
          : undefined
      );
    }),
    combine: results => {
      const listings: Record<string, WorktreesResponse | undefined> = {};
      workspaceIds.forEach((id, index) => {
        listings[id] = results[index]?.data;
      });
      return listings;
    },
  });
}

/**
 * Reconcile the known row first, then reread — the owner's invalidation contract. The action does
 * not wait for the reread, so a slow catalog does not keep its dialog open.
 */
function reconcileThenInvalidate(
  queryClient: QueryClient,
  workspaceID: string,
  worktree: WorktreePayload,
  computerId?: ComputerId
): void {
  const keys = workspaceKeys.forComputer(computerId);
  queryClient.setQueryData<WorktreesResponse>(keys.worktrees(workspaceID), current =>
    reconcileWorktreeList(current, worktree)
  );
  void queryClient.invalidateQueries({ queryKey: keys.worktrees(workspaceID) });
}

export function useCreateWorktree(workspaceID: string, computerId?: ComputerId) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const scopedComputerId = useCurrentComputerId(computerId);
  // Stamped with the acting profile — `default` while the aggregate is on.
  const { aggregate, destination } = useProfileReadScope();

  return useMutation({
    mutationFn: (params: CreateWorktreeParams) =>
      isRemoteComputerId(scopedComputerId)
        ? createWorktree(workspaceID, params, destination, undefined, scopedComputerId)
        : createWorktree(workspaceID, params, destination),
    // The 202 payload is the pending row; it appears in every list immediately
    // and materializes daemon-side.
    onSuccess: worktree => {
      // Only under the aggregate, and naming the owner the daemon returned
      // rather than the one we asked for — an echoed request could never
      // surface a misfile (US-012.AC-2).
      if (aggregate) {
        notifyUser({
          message: createdInProfileToast(worktree.profile_name, locale),
          tone: "success",
        });
      }
      reconcileThenInvalidate(queryClient, workspaceID, worktree, scopedComputerId);
    },
  });
}

export function useCancelWorktreeCreate(workspaceID: string, computerId?: ComputerId) {
  const queryClient = useQueryClient();
  const scopedComputerId = useCurrentComputerId(computerId);

  return useMutation({
    mutationFn: (worktreeID: string) =>
      isRemoteComputerId(scopedComputerId)
        ? cancelWorktreeCreate(workspaceID, worktreeID, undefined, scopedComputerId)
        : cancelWorktreeCreate(workspaceID, worktreeID),
    onSuccess: (_data, worktreeID) => {
      const keys = workspaceKeys.forComputer(scopedComputerId);
      queryClient.setQueryData<WorktreesResponse>(keys.worktrees(workspaceID), current =>
        removeWorktreeFromList(current, worktreeID)
      );
      void queryClient.invalidateQueries({ queryKey: keys.worktrees(workspaceID) });
    },
  });
}

/**
 * Also the "It's back" path: adopting a registered `missing` path revalidates
 * Git identity and restores that record to `ready`.
 */
export function useAdoptWorktree(workspaceID: string, profile?: string, computerId?: ComputerId) {
  const queryClient = useQueryClient();
  const scopedComputerId = useCurrentComputerId(computerId);

  return useMutation({
    mutationFn: (params: AdoptWorktreeParams) =>
      isRemoteComputerId(scopedComputerId)
        ? adoptWorktree(workspaceID, params, undefined, profile, scopedComputerId)
        : adoptWorktree(workspaceID, params, undefined, profile),
    onSuccess: worktree =>
      reconcileThenInvalidate(queryClient, workspaceID, worktree, scopedComputerId),
  });
}

interface WorktreeCleanupVariables {
  confirmSubmodules?: boolean;
  worktreeID: string;
  force?: boolean;
  /** Opt-in: also delete the recorded local branch after cleanup. */
  deleteBranch?: boolean;
}

/**
 * Reports an opted-in branch deletion. An unmerged branch offers one forced
 * retry: cleanup is already done, so repeating it only re-runs the branch step.
 */
function reportBranchOutcome(
  outcome: WorktreeBranchOutcome | null,
  forced: boolean,
  forceDelete: () => Promise<WorktreeBranchOutcome | null>,
  locale: Locale = getLocale()
): void {
  if (!outcome) return;
  const retry = !outcome.deleted && outcome.reason === "not_fully_merged" && !forced;
  notifyUser({
    message: describeBranchOutcome(outcome, locale),
    tone: outcome.deleted ? "success" : "warning",
    action: retry
      ? {
          label: m.workspace_delete_anyway({}, { locale }),
          onClick: () => {
            void forceDelete().then(
              next => reportBranchOutcome(next, true, forceDelete, locale),
              (error: unknown) =>
                notifyUser({
                  message:
                    error instanceof Error
                      ? error.message
                      : m.workspace_branch_deletion_failed({}, { locale }),
                  tone: "error",
                })
            );
          },
        }
      : undefined,
  });
}

/** Removes one authorized checkout and clears only its matching UI scope after success. */
export function useRemoveWorktree(workspaceID: string, profile?: string, computerId?: ComputerId) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const scopedComputerId = useCurrentComputerId(computerId);
  const remoteScope = isRemoteComputerId(scopedComputerId) ? { computerId: scopedComputerId } : {};

  return useMutation({
    mutationFn: ({
      worktreeID,
      force,
      deleteBranch,
      confirmSubmodules,
    }: WorktreeCleanupVariables) =>
      removeWorktree(workspaceID, worktreeID, {
        force,
        deleteBranch,
        profile,
        ...(confirmSubmodules ? { confirmSubmodules } : {}),
        ...remoteScope,
      }),
    onSuccess: (outcome, variables) => {
      reportBranchOutcome(
        outcome,
        Boolean(variables.force),
        () =>
          removeWorktree(workspaceID, variables.worktreeID, {
            force: true,
            deleteBranch: true,
            profile,
            ...remoteScope,
          }),
        locale
      );
      if (!isRemoteComputerId(scopedComputerId)) {
        activeWorkspaceStore.trigger.worktreeRemoved({
          workspaceId: workspaceID,
          worktreeId: variables.worktreeID,
        });
      }
      const keys = workspaceKeys.forComputer(scopedComputerId);
      queryClient.setQueryData<WorktreesResponse>(keys.worktrees(workspaceID), current =>
        removeWorktreeFromList(current, variables.worktreeID)
      );
      queryClient.removeQueries({
        queryKey: keys.worktreeDetail(workspaceID, variables.worktreeID),
      });
      void queryClient.invalidateQueries({ queryKey: keys.worktrees(workspaceID) });
    },
  });
}

/** Dismisses retained metadata and refreshes the catalog without deleting session/run history. */
export function useDismissWorktree(workspaceID: string, profile?: string, computerId?: ComputerId) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const scopedComputerId = useCurrentComputerId(computerId);
  const remoteScope = isRemoteComputerId(scopedComputerId) ? { computerId: scopedComputerId } : {};

  return useMutation({
    mutationFn: ({ worktreeID, force, deleteBranch }: WorktreeCleanupVariables) =>
      dismissWorktree(workspaceID, worktreeID, { force, deleteBranch, profile, ...remoteScope }),
    onSuccess: (outcome, variables) => {
      reportBranchOutcome(
        outcome,
        Boolean(variables.force),
        () =>
          dismissWorktree(workspaceID, variables.worktreeID, {
            force: true,
            deleteBranch: true,
            profile,
            ...remoteScope,
          }),
        locale
      );
      if (!isRemoteComputerId(scopedComputerId)) {
        activeWorkspaceStore.trigger.worktreeRemoved({
          workspaceId: workspaceID,
          worktreeId: variables.worktreeID,
        });
      }
      const keys = workspaceKeys.forComputer(scopedComputerId);
      queryClient.setQueryData<WorktreesResponse>(keys.worktrees(workspaceID), current =>
        removeWorktreeFromList(current, variables.worktreeID)
      );
      void queryClient.invalidateQueries({ queryKey: keys.worktrees(workspaceID) });
    },
  });
}
