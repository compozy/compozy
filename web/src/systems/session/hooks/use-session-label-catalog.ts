import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { useCallback, useEffect, useRef, useState } from "react";
import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  type InfiniteData,
  type UseInfiniteQueryResult,
  type UseQueryResult,
} from "@tanstack/react-query";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { ComputerChangePayload, ComputerPayload } from "@/systems/computers";

import {
  editSessionLabelCatalog,
  isSessionLabelUnsupportedError,
  patchSessionRootLabels,
  SessionLabelApiError,
  type SessionRootLabelsScope,
} from "../adapters/session-labels-api";
import { invalidateWorkspaceSessionCatalog } from "../lib/session-query-invalidation";
import { sessionKeys } from "../lib/query-keys";
import {
  invalidateSessionLabelCatalog,
  invalidateSessionRootLabels,
  isRemoteLabelCatalogKey,
  isRemoteLabelCatalogPaused,
  sessionArchivedLabelsOptions,
  sessionLabelCatalogOptions,
  sessionRootLabelsOptions,
} from "../lib/session-labels-query-options";
import type {
  SessionLabelCatalogEditRequest,
  SessionLabelCatalogEditResponse,
  SessionLabelCatalogResponse,
  SessionLabelPayload,
  SessionRootLabelsPatchRequest,
  SessionRootLabelsResponse,
} from "../lib/session-labels-types";

function isForbiddenCatalogError(err: unknown): boolean {
  return (
    err instanceof SessionLabelApiError &&
    (err.status === 403 || err.labelCode === "session_label_forbidden")
  );
}

export interface UseSessionLabelCatalogOptions {
  profile?: string;
  computerId?: ComputerId;
  enabled?: boolean;
  includeArchived?: boolean;
}

function deriveLabelCatalogView(
  activeQuery: UseQueryResult<SessionLabelCatalogResponse>,
  archivedQuery: UseInfiniteQueryResult<InfiniteData<SessionLabelCatalogResponse>>,
  includeArchived: boolean
) {
  const archivedUnsupported =
    includeArchived && isSessionLabelUnsupportedError(archivedQuery.error);
  const archivedForbidden = includeArchived && isForbiddenCatalogError(archivedQuery.error);
  const archivedError = includeArchived && archivedQuery.isError ? archivedQuery.error : null;
  const unsupported = isSessionLabelUnsupportedError(activeQuery.error) || archivedUnsupported;
  const forbidden = isForbiddenCatalogError(activeQuery.error) || archivedForbidden;

  const activeGroups = forbidden || activeQuery.isError ? [] : (activeQuery.data?.groups ?? []);
  const activeLabels = forbidden || activeQuery.isError ? [] : (activeQuery.data?.labels ?? []);
  const archivedLabels: SessionLabelPayload[] =
    !includeArchived || forbidden || archivedForbidden || archivedQuery.isError
      ? []
      : (archivedQuery.data?.pages.flatMap(page => page.labels) ?? []);

  return {
    catalog: forbidden || activeQuery.isError ? undefined : activeQuery.data,
    groups: activeGroups,
    labels: activeLabels,
    revision: activeQuery.data?.revision ?? "c0",
    archivedLabels,
    archivedError,
    archivedForbidden,
    hasMoreArchived:
      includeArchived &&
      !forbidden &&
      !archivedForbidden &&
      !archivedQuery.isError &&
      archivedQuery.hasNextPage,
    isLoadingArchived: includeArchived && archivedQuery.isLoading,
    isFetchingMoreArchived: includeArchived && archivedQuery.isFetchingNextPage,
    unsupported,
    forbidden,
  };
}

type LabelCatalogComputer = Pick<
  ComputerPayload,
  "id" | "status" | "version" | "last_connected_at" | "route_in_use"
>;

function hasLabelCatalogRoute(computer: LabelCatalogComputer): boolean {
  // An SSH service warning can leave the route open.
  return (
    isRemoteComputerId(computer.id) &&
    (computer.status === "connected" ||
      (computer.status === "needs_attention" && Boolean(computer.route_in_use)))
  );
}

/** Treat stream changes as wake signals. The list remains authoritative after a stream reset. */
export function useSessionLabelCatalogRecovery(computers: readonly LabelCatalogComputer[]) {
  const queryClient = useQueryClient();
  const reachable = useRef<Map<string, LabelCatalogComputer> | null>(null);
  const resumeCatalogs = useCallback(
    (id?: string) => {
      const queryKey = id ? sessionKeys.forComputer(id).labelCatalogs() : undefined;
      for (const query of queryClient.getQueryCache().findAll({ queryKey, type: "active" })) {
        if (!id && !isRemoteLabelCatalogKey(query.queryKey)) continue;
        const resume = (error: unknown) => {
          if (!isRemoteLabelCatalogPaused(error) || (id && !reachable.current?.has(id))) return;
          void queryClient.invalidateQueries(
            {
              queryKey: query.queryKey,
              exact: true,
              predicate: current => current === query && current.state.error === error,
            },
            { cancelRefetch: false }
          );
        };
        // A read from the old connection can fail after the registry reports the upgrade.
        if (query.promise) void query.promise.catch(resume);
        else resume(query.state.error);
      }
    },
    [queryClient]
  );

  const update = useCallback(
    (computer: LabelCatalogComputer, before = reachable.current) => {
      const known = reachable.current;
      if (!known) return;
      const { id } = computer;
      if (!hasLabelCatalogRoute(computer)) {
        known.delete(id);
        return;
      }
      const last = before?.get(id);
      known.set(id, computer);
      if (!before) return;
      if (
        last &&
        last.version === computer.version &&
        last.last_connected_at === computer.last_connected_at
      )
        return;
      resumeCatalogs(id);
    },
    [resumeCatalogs]
  );

  useEffect(() => {
    const before = reachable.current;
    reachable.current = new Map();
    for (const computer of computers) update(computer, before);
  }, [computers, update]);

  const onComputerChanged = useCallback(
    (change: ComputerChangePayload) => {
      const { computer, computer_id: id, removed } = change;
      if (removed && id) reachable.current?.delete(id);
      else if (computer?.enabled) update(computer);
      else if (computer) reachable.current?.delete(computer.id);
    },
    [update]
  );
  const onReset = useCallback(() => {
    // A replay gap can hide a reconnect. Active remote reads can outlive the last known route.
    resumeCatalogs();
  }, [resumeCatalogs]);

  return { onComputerChanged, onReset };
}

export function useSessionLabelCatalog({
  profile,
  computerId = LOCAL_COMPUTER_ID,
  enabled = true,
  includeArchived = false,
}: UseSessionLabelCatalogOptions) {
  const queryClient = useQueryClient();
  const activeQuery = useQuery({
    ...sessionLabelCatalogOptions(profile, computerId),
    enabled,
  });
  const archivedQuery = useInfiniteQuery({
    ...sessionArchivedLabelsOptions(profile, computerId),
    enabled: enabled && includeArchived && !isSessionLabelUnsupportedError(activeQuery.error),
  });

  const editMutation = useMutation({
    mutationFn: (edit: SessionLabelCatalogEditRequest) =>
      editSessionLabelCatalog(edit, { profile }, computerId),
    onSuccess: async () => {
      await invalidateSessionLabelCatalog(queryClient, profile, computerId);
    },
  });

  const derived = deriveLabelCatalogView(activeQuery, archivedQuery, includeArchived);

  return {
    ...derived,
    fetchMoreArchived: archivedQuery.fetchNextPage,
    isLoading: activeQuery.isLoading,
    isFetching: activeQuery.isFetching,
    error: activeQuery.error,
    refetch: async () => {
      const activeResult = await activeQuery.refetch();
      if (includeArchived) await archivedQuery.refetch();
      return activeResult;
    },
    refetchArchived: async () => archivedQuery.refetch(),
    editCatalog: editMutation.mutateAsync,
    isEditing: editMutation.isPending,
    editError: editMutation.error,
    resetEditError: editMutation.reset,
  };
}

export function useSessionRootLabels(
  scope: SessionRootLabelsScope | null,
  computerId: ComputerId = LOCAL_COMPUTER_ID,
  enabled = true
) {
  return useQuery({
    ...sessionRootLabelsOptions(
      scope ?? { workspaceId: "", sessionId: "", profile: "" },
      computerId
    ),
    enabled: enabled && scope !== null && scope.sessionId.trim() !== "",
  });
}

export interface BulkRootLabelFailure {
  sessionId: string;
  workspaceId: string;
  sessionTitle: string;
  message: string;
  code: string | null;
}

export interface BulkRootLabelOutcome {
  succeededIds: string[];
  failures: BulkRootLabelFailure[];
}

export interface QuickCreateAndApplyResult {
  createdLabel: SessionLabelPayload | null;
  newCatalogRevision: string | null;
  applied: SessionRootLabelsResponse | null;
  createError: Error | null;
  applyError: Error | null;
  aborted?: boolean;
}

export function useSessionRootLabelsMutation() {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const [isPending, setIsPending] = useState(false);
  const pendingCountRef = useRef(0);

  const beginPending = useCallback(() => {
    pendingCountRef.current += 1;
    setIsPending(true);
  }, []);

  const endPending = useCallback(() => {
    pendingCountRef.current = Math.max(0, pendingCountRef.current - 1);
    if (pendingCountRef.current === 0) setIsPending(false);
  }, []);

  const patchRoot = useCallback(
    async (
      scope: SessionRootLabelsScope,
      body: SessionRootLabelsPatchRequest,
      computerId: ComputerId = LOCAL_COMPUTER_ID
    ): Promise<SessionRootLabelsResponse> => {
      beginPending();
      try {
        const result = await patchSessionRootLabels(scope, body, computerId);
        await invalidateSessionRootLabels(queryClient, scope, computerId);
        return result;
      } finally {
        endPending();
      }
    },
    [beginPending, endPending, queryClient]
  );

  /**
   * Quick-create a label in the owner's catalog and apply it to one root (`US-001.EC-2`).
   * Keeps creation and assignment outcomes separate so if creation succeeds and assignment fails,
   * the caller retains the created label and retries only the assignment.
   */
  const createAndApply = useCallback(
    async (input: {
      scope: SessionRootLabelsScope;
      computerId: ComputerId;
      expectedCatalogRevision: string;
      expectedRootRevision: string;
      name: string;
      color: string;
      groupId: string | null;
      shouldContinue?: () => boolean;
    }): Promise<QuickCreateAndApplyResult> => {
      beginPending();
      let created: SessionLabelCatalogEditResponse | null = null;
      try {
        try {
          created = await editSessionLabelCatalog(
            {
              op: "create_label",
              expected_revision: input.expectedCatalogRevision,
              name: input.name,
              color: input.color,
              group_id: input.groupId,
            },
            { profile: input.scope.profile },
            input.computerId
          );
        } catch (err) {
          return {
            createdLabel: null,
            newCatalogRevision: null,
            applied: null,
            createError:
              err instanceof Error
                ? err
                : new Error(m.session_actions_failed_to_create_label({}, { locale })),
            applyError: null,
          };
        }

        const createdLabel = created.label ?? null;
        if (input.shouldContinue && !input.shouldContinue()) {
          return {
            createdLabel,
            newCatalogRevision: created.revision,
            applied: null,
            createError: null,
            applyError: null,
            aborted: true,
          };
        }

        try {
          await invalidateSessionLabelCatalog(queryClient, input.scope.profile, input.computerId);
        } catch (err) {
          return {
            createdLabel,
            newCatalogRevision: created.revision,
            applied: null,
            createError:
              err instanceof Error
                ? err
                : new Error(m.session_actions_failed_to_refresh_label_catalog({}, { locale })),
            applyError: null,
          };
        }

        if (!createdLabel) {
          return {
            createdLabel: null,
            newCatalogRevision: created.revision,
            applied: null,
            createError: new Error(
              m.session_actions_label_creation_did_not_return_a_label({}, { locale })
            ),
            applyError: null,
          };
        }

        if (input.shouldContinue && !input.shouldContinue()) {
          return {
            createdLabel,
            newCatalogRevision: created.revision,
            applied: null,
            createError: null,
            applyError: null,
            aborted: true,
          };
        }

        try {
          const applied = await patchSessionRootLabels(
            input.scope,
            {
              expected_revision: input.expectedRootRevision,
              catalog_revision: created.revision,
              add: [createdLabel.id],
            },
            input.computerId
          );
          await invalidateSessionRootLabels(queryClient, input.scope, input.computerId);
          return {
            createdLabel,
            newCatalogRevision: created.revision,
            applied,
            createError: null,
            applyError: null,
          };
        } catch (err) {
          return {
            createdLabel,
            newCatalogRevision: created.revision,
            applied: null,
            createError: null,
            applyError:
              err instanceof Error
                ? err
                : new Error(m.session_actions_failed_to_apply_label({}, { locale })),
          };
        }
      } finally {
        endPending();
      }
    },
    [beginPending, endPending, queryClient, locale]
  );

  /**
   * Applies one guarded PATCH per explicitly selected eligible root (`US-004`).
   * Never stops early on a single root failure so partial recovery reports exact per-root outcomes.
   */
  const patchBulkRoots = useCallback(
    async (
      targets: readonly {
        scope: SessionRootLabelsScope;
        title: string;
        body: SessionRootLabelsPatchRequest;
      }[],
      computerId: ComputerId = LOCAL_COMPUTER_ID
    ): Promise<BulkRootLabelOutcome> => {
      beginPending();
      const succeededIds: string[] = [];
      const failures: BulkRootLabelFailure[] = [];
      const invalidatedWorkspaces = new Set<string>();
      const invalidatedRoots = new Map<string, { workspaceId: string; sessionId: string }>();
      try {
        for (const target of targets) {
          try {
            // react-doctor-disable-next-line react-doctor/async-await-in-loop -- sequential per-root guarded PATCHes avoid SQLite lock contention and preserve deterministic failure order
            await patchSessionRootLabels(target.scope, target.body, computerId);
            succeededIds.push(target.scope.sessionId);
            invalidatedWorkspaces.add(target.scope.workspaceId);
            invalidatedRoots.set(`${target.scope.workspaceId}:${target.scope.sessionId}`, {
              workspaceId: target.scope.workspaceId,
              sessionId: target.scope.sessionId,
            });
          } catch (err) {
            const stale =
              err instanceof SessionLabelApiError && err.labelCode === "session_label_stale";
            if (stale) {
              invalidatedRoots.set(`${target.scope.workspaceId}:${target.scope.sessionId}`, {
                workspaceId: target.scope.workspaceId,
                sessionId: target.scope.sessionId,
              });
            }
            failures.push({
              sessionId: target.scope.sessionId,
              workspaceId: target.scope.workspaceId,
              sessionTitle: target.title,
              message:
                err instanceof Error
                  ? err.message
                  : m.session_actions_failed_to_update_session_labels({}, { locale }),
              code: err instanceof SessionLabelApiError ? err.code : null,
            });
          }
        }
        const keys = sessionKeys.forComputer(computerId);
        await Promise.all([
          ...[...invalidatedRoots.values()].map(root =>
            queryClient.invalidateQueries(
              { queryKey: keys.rootLabelsRoot(root.workspaceId, root.sessionId) },
              { cancelRefetch: false }
            )
          ),
          ...[...invalidatedWorkspaces].map(workspaceId =>
            invalidateWorkspaceSessionCatalog(queryClient, workspaceId, computerId)
          ),
        ]);
        return { succeededIds, failures };
      } finally {
        endPending();
      }
    },
    [beginPending, endPending, queryClient, locale]
  );

  return {
    patchRoot,
    createAndApply,
    patchBulkRoots,
    isPending,
  };
}
