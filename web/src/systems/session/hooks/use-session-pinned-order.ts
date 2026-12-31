import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { useMutation, useQueryClient, type InfiniteData } from "@tanstack/react-query";
import { toast } from "@compozy/ui";

import { isRemoteComputerId, normalizeComputerId } from "@/lib/computer-scope";

import { reorderPinnedSessions } from "../adapters/session-folders-api";
import { sessionKeys } from "../lib/query-keys";
import { sessionCatalogPagesRows } from "../lib/session-catalog-ancestors";
import {
  applySessionSlotOrder,
  MAX_SESSION_LAYOUT_ORDER,
  patchCatalogPages,
  pinnedReorderBatches,
} from "../lib/session-folders";
import type { SessionListPair } from "../lib/session-list-groups";
import type { SessionCatalogPageResponse, SessionPayload } from "../types";

type CatalogEnvelope = InfiniteData<SessionCatalogPageResponse>;

interface PinnedReorderVariables {
  sessionIds: readonly string[];
  batches: readonly (readonly string[])[];
}

function extractOrderedIds(
  sessions: readonly SessionPayload[],
  wanted: ReadonlySet<string>
): string[] {
  const ids: string[] = [];
  for (const session of sessions) {
    if (wanted.has(session.id)) ids.push(session.id);
  }
  return ids;
}

function isInfiniteCatalogEnvelope(value: unknown): value is CatalogEnvelope {
  if (!value || typeof value !== "object") return false;
  return (
    Array.isArray(Reflect.get(value, "pages")) && Array.isArray(Reflect.get(value, "pageParams"))
  );
}

function activePinnedOrder(
  queryClient: ReturnType<typeof useQueryClient>,
  catalogPrefix: readonly unknown[],
  sessionIds: readonly string[],
  currentSessions?: readonly SessionPayload[]
): string[] | null {
  const wanted = new Set(sessionIds);
  if (wanted.size !== sessionIds.length) return null;
  if (currentSessions) {
    const visible = extractOrderedIds(currentSessions, wanted);
    if (visible.length === sessionIds.length) return visible;
  }
  for (const queryType of ["active", "all"] as const) {
    for (const [key, envelope] of queryClient.getQueriesData<unknown>({
      queryKey: catalogPrefix,
      type: queryType,
    })) {
      if (
        !isInfiniteCatalogEnvelope(envelope) ||
        key.length !== catalogPrefix.length + 1 ||
        (key.at(-1) as { sort?: string } | undefined)?.sort !== "pinned"
      ) {
        continue;
      }
      const before = extractOrderedIds(sessionCatalogPagesRows(envelope.pages), wanted);
      if (before.length === sessionIds.length) return before;
    }
  }
  return null;
}

function resolvePinnedReorderBatches(
  queryClient: ReturnType<typeof useQueryClient>,
  catalogPrefix: readonly unknown[],
  sessionIds: readonly string[],
  currentSessions?: readonly SessionPayload[]
): string[][] {
  if (sessionIds.length === 0) return [];
  if (sessionIds.length <= MAX_SESSION_LAYOUT_ORDER) return [[...sessionIds]];
  const before = activePinnedOrder(queryClient, catalogPrefix, sessionIds, currentSessions);
  if (before) return pinnedReorderBatches(before, sessionIds, MAX_SESSION_LAYOUT_ORDER);
  return [[...sessionIds]];
}

/**
 * Manual order of the Pinned section for one (computer, workspace, profile) pair, the scope its
 * writes are authorized in. A reorder patches every served Pinned envelope across all accumulated
 * pages at once, sends only the changed slots in batches within `MAX_SESSION_LAYOUT_ORDER`,
 * restores the ones still showing the patch when the daemon refuses, and rereads the workspace's
 * lists either way. Absent (`undefined`) without a pair: an aggregate list shows pins of several
 * pairs and offers no reorder.
 */
export function useSessionPinnedOrder(
  pair: SessionListPair | null,
  currentSessions?: readonly SessionPayload[]
): ((sessionIds: readonly string[]) => void) | undefined {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const computerId = normalizeComputerId(pair?.computerId);
  const remote = isRemoteComputerId(computerId);
  const keys = sessionKeys.forComputer(computerId);
  const workspaceId = pair?.workspaceId ?? "";
  const profile = pair?.profile ?? "";
  const catalogPrefix = [...keys.workspaceLists(workspaceId), "page"] as const;
  const mutationKey = [
    ...sessionKeys.all,
    "pinned-order",
    computerId,
    workspaceId,
    profile.trim(),
  ] as const;
  const mutation = useMutation({
    mutationKey,
    // Shares the layout writes' scope so rapid reorders reach the daemon in the order made.
    scope: {
      id: remote
        ? `session-layout:${computerId}:${workspaceId}:${profile.trim()}`
        : `session-layout:${workspaceId}:${profile.trim()}`,
    },
    mutationFn: ({ batches }: PinnedReorderVariables) =>
      batches.reduce<Promise<unknown>>(
        (chain, batch) =>
          chain.then(() =>
            remote
              ? reorderPinnedSessions(
                  { workspaceId, profile: profile || undefined },
                  batch,
                  computerId
                )
              : reorderPinnedSessions({ workspaceId, profile: profile || undefined }, batch)
          ),
        Promise.resolve()
      ),
    onMutate: async ({ sessionIds }: PinnedReorderVariables) => {
      await queryClient.cancelQueries({ queryKey: keys.workspaceLists(workspaceId) });
      const previous = queryClient.getQueriesData<unknown>({ queryKey: catalogPrefix });
      // Each patched envelope with what it held and what the patch wrote, so a failure restores
      // only envelopes still showing the patch and keeps any newer read.
      const patched: Array<{
        key: readonly unknown[];
        before: CatalogEnvelope;
        written: CatalogEnvelope;
      }> = [];
      for (const [key, envelope] of previous) {
        if (
          !isInfiniteCatalogEnvelope(envelope) ||
          key.length !== catalogPrefix.length + 1 ||
          (key.at(-1) as { sort?: string } | undefined)?.sort !== "pinned"
        ) {
          continue;
        }
        const written: CatalogEnvelope = {
          ...envelope,
          pages: patchCatalogPages(envelope.pages, sessions =>
            applySessionSlotOrder(sessions, sessionIds)
          ),
        };
        // The cache may structurally share the patch, so compare against what it actually holds.
        const held = queryClient.setQueryData<CatalogEnvelope>(key, written);
        if (held) patched.push({ key, before: envelope, written: held });
      }
      return { patched };
    },
    onError: (error, _variables, context) => {
      for (const { key, before, written } of context?.patched ?? []) {
        if (queryClient.getQueryData<CatalogEnvelope>(key) === written) {
          queryClient.setQueryData<CatalogEnvelope>(key, before);
        }
      }
      toast.error(m.session_actions_couldnt_reorder_the_pinned_sessions({}, { locale }), {
        description: error instanceof Error ? error.message : undefined,
      });
    },
    // A read between two queued writes would show the order before the second one.
    onSettled: () => {
      if (queryClient.isMutating({ mutationKey }) > 1) return;
      void queryClient.invalidateQueries({ queryKey: keys.workspaceLists(workspaceId) });
    },
  });
  if (pair === null) return undefined;
  return sessionIds => {
    const batches = resolvePinnedReorderBatches(
      queryClient,
      catalogPrefix,
      sessionIds,
      currentSessions
    );
    if (batches.length === 0) return;
    mutation.mutate({ sessionIds, batches });
  };
}
