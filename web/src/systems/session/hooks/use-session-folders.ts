import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import {
  useMutation,
  useMutationState,
  useQuery,
  useQueryClient,
  type InfiniteData,
  type QueryKey,
} from "@tanstack/react-query";
import { toast } from "@compozy/ui";
import { useMemo } from "react";

import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import {
  createSessionFolder,
  deleteSessionFolder,
  moveSessionToFolder,
  renameSessionFolder,
  reorderSessionFolders,
  reorderSessions,
  type SessionLayoutScope,
} from "../adapters/session-folders-api";
import { sessionKeys } from "../lib/query-keys";
import { sessionFoldersOptions } from "../lib/session-catalog-options";
import {
  applyFolderRemoval,
  applySessionMove,
  applySessionOrder,
  applySessionsMovedFirst,
  patchCatalogPages,
  shiftId,
} from "../lib/session-folders";
import {
  pendingSessionLayoutEdit,
  pendingSessionLayoutFilter,
  sessionLayoutMutationKey,
  type PendingSessionLayoutEdit,
} from "../lib/session-list-partitions";
import type { SessionCatalogPageResponse, SessionFolderPayload, SessionPayload } from "../types";

/** Folder layout of the workspace list plus the operator's layout verbs. */
export interface SessionListLayout {
  folders: readonly SessionFolderPayload[];
  createFolder: (name: string) => Promise<SessionFolderPayload>;
  renameFolder: (folderId: string, name: string) => Promise<void>;
  deleteFolder: (folderId: string) => Promise<void>;
  /** Keyboard alternative to dragging a folder header. */
  moveFolder: (folderId: string, delta: -1 | 1) => void;
  reorderFolders: (folderIds: readonly string[]) => void;
  /** Moves a session to the end of a folder, or back to the root when `folderId` is null. */
  moveSession: (sessionId: string, folderId: string | null) => void;
  /**
   * Moves several sessions into a folder, or the root when `folderId` is null, in
   * one atomic write. They land first in the container, in the listed order.
   * Rejects after the daemon refuses; the failure is already reported.
   */
  moveSessions: (sessionIds: readonly string[], folderId: string | null) => Promise<void>;
  /** Pins a container's full visible order; `folderId` null is the workspace root. */
  reorderSessions: (folderId: string | null, sessionIds: readonly string[]) => void;
}

/** The folder layout once loaded, or the failed first read and its retry. */
export interface SessionFoldersState {
  layout?: SessionListLayout;
  /** Folders still in memory when an offline/read-only computer cannot mutate (`F10`, `F11`). */
  cachedFolders?: readonly SessionFolderPayload[];
  loading?: boolean;
  pendingEdits?: readonly PendingSessionLayoutEdit[];
  /** Set when the folder list could not be read; the list stays flat until a retry loads it. */
  loadError?: { retry: () => void };
}

type CatalogEnvelope = InfiniteData<SessionCatalogPageResponse>;
type PatchedEntry = { key: QueryKey; before: unknown; written: unknown };

function isInfiniteCatalogKey(key: QueryKey, catalogPrefixLength: number): boolean {
  if (key.length !== catalogPrefixLength + 1) return false;
  const tail = key[catalogPrefixLength];
  return typeof tail === "object" && tail !== null;
}

function isInfiniteCatalogEnvelope(value: unknown): value is CatalogEnvelope {
  if (!value || typeof value !== "object") return false;
  return (
    Array.isArray(Reflect.get(value, "pages")) && Array.isArray(Reflect.get(value, "pageParams"))
  );
}

/**
 * Session folders for one workspace and acting profile. Layout writes patch the
 * served catalog page and folder list optimistically, restore both envelopes
 * when the daemon refuses, and reread the workspace list family either way.
 */
export function useSessionFolders(options: {
  workspaceId: string | null;
  profile: string;
  enabled: boolean;
  computerId?: ComputerId;
  /** Offline or lacking `sessions:operate`: reads in-memory cache only, no requests or verbs (`F10`, `F11`). */
  readOnly?: boolean;
}): SessionFoldersState {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const computerId = normalizeComputerId(options.computerId);
  const remote = isRemoteComputerId(computerId);
  const keys = sessionKeys.forComputer(computerId);
  const workspaceId = options.workspaceId ?? "";
  const scope: SessionLayoutScope = { workspaceId, profile: options.profile || undefined };
  const readOnly = options.readOnly === true;
  const enabled = options.enabled && !readOnly && workspaceId !== "";
  const foldersQuery = useQuery({ ...sessionFoldersOptions(scope, computerId), enabled });
  const foldersKey = keys.folders(workspaceId, options.profile);
  const catalogPrefix = [...keys.workspaceLists(workspaceId), "page"] as const;

  /** Patches every served infinite catalog envelope; `manual` says whether that page is in Manual sort. */
  const patchSessions = (
    update: (sessions: readonly SessionPayload[], manual: boolean) => SessionPayload[],
    patched?: PatchedEntry[]
  ) => {
    for (const [key, envelope] of queryClient.getQueriesData<unknown>({
      queryKey: catalogPrefix,
    })) {
      if (
        !isInfiniteCatalogKey(key, catalogPrefix.length) ||
        !isInfiniteCatalogEnvelope(envelope)
      ) {
        continue;
      }
      const filters = key[catalogPrefix.length] as { folder?: string; sort?: string };
      // A membership edit changes two independent cursor chains and their totals.
      // Keep their envelopes intact until the authoritative reread.
      if (filters.folder) continue;
      const manual = filters.sort === "manual";
      const next: CatalogEnvelope = {
        ...envelope,
        pages: patchCatalogPages(envelope.pages, sessions => update(sessions, manual)),
      };
      const held = queryClient.setQueryData<CatalogEnvelope>(key, next);
      if (patched && held !== undefined) {
        patched.push({ key, before: envelope, written: held });
      }
    }
  };
  const patchFolders = (
    update: (folders: SessionFolderPayload[]) => SessionFolderPayload[],
    patched?: PatchedEntry[]
  ) => {
    const before = queryClient.getQueryData<SessionFolderPayload[]>(foldersKey);
    if (!before) return;
    const held = queryClient.setQueryData<SessionFolderPayload[]>(foldersKey, update(before));
    if (patched && held !== undefined) {
      patched.push({ key: foldersKey, before, written: held });
    }
  };

  const mutationKey = sessionLayoutMutationKey(workspaceId, options.profile, computerId);
  const pendingWrites = useMutationState({
    filters: pendingSessionLayoutFilter(workspaceId, options.profile, computerId),
    select: entry => pendingSessionLayoutEdit(entry.state.variables),
  });
  const pendingEdits = useMemo(() => pendingWrites.flat(), [pendingWrites]);

  const mutation = useMutation({
    mutationKey,
    // One scope per computer, workspace and profile runs layout writes one at a time, so
    // rapid reorders reach the daemon in the order the operator made them.
    scope: {
      id: remote
        ? `session-layout:${computerId}:${workspaceId}:${options.profile.trim()}`
        : `session-layout:${workspaceId}:${options.profile.trim()}`,
    },
    mutationFn: (run: LayoutWrite) => run.request(),
    onMutate: async (run: LayoutWrite) => {
      await queryClient.cancelQueries({ queryKey: keys.workspaceLists(workspaceId) });
      const patched: PatchedEntry[] = [];
      run.optimistic?.(patched);
      return { patched };
    },
    onError: (error, run, context) => {
      for (const entry of context?.patched ?? []) {
        if (queryClient.getQueryData(entry.key) === entry.written) {
          queryClient.setQueryData(entry.key, entry.before);
        }
      }
      toast.error(run.failure, { description: error instanceof Error ? error.message : undefined });
    },
    onSettled: () => queryClient.invalidateQueries({ queryKey: keys.workspaceLists(workspaceId) }),
  });
  const write = (run: LayoutWrite) => mutation.mutateAsync(run).then(() => undefined);
  const fireAndForget = (run: LayoutWrite) => void write(run).catch(() => undefined);
  const targetComputer = remote ? computerId : undefined;

  // Offline or lacking `sessions:operate`: keep cached folders visible without mutations (`F10`, `F11`).
  if (readOnly) {
    return foldersQuery.data ? { cachedFolders: foldersQuery.data } : {};
  }
  // Without the folder list, foldered rows would render as root members and a
  // root reorder would unfile them, so the list stays flat until it loads.
  if (!enabled) return {};
  if (foldersQuery.data === undefined) {
    return foldersQuery.isError
      ? { loadError: { retry: () => void foldersQuery.refetch() } }
      : { loading: true };
  }
  const folders = foldersQuery.data;

  const folderOrderWrite = (folderIds: readonly string[]): LayoutWrite => ({
    failure: m.session_actions_couldnt_reorder_the_folders({}, { locale }),
    request: () =>
      targetComputer
        ? reorderSessionFolders(scope, folderIds, targetComputer)
        : reorderSessionFolders(scope, folderIds),
    optimistic: patched =>
      patchFolders(current => {
        const byId = new Map(current.map(folder => [folder.id, folder]));
        return folderIds.flatMap((id, position) => {
          const folder = byId.get(id);
          return folder ? [{ ...folder, position }] : [];
        });
      }, patched),
  });

  const layout: SessionListLayout = {
    folders,
    createFolder: async name => {
      const created = targetComputer
        ? createSessionFolder(scope, name, targetComputer)
        : createSessionFolder(scope, name);
      try {
        const folder = await created;
        patchFolders(current => [folder, ...current]);
        await queryClient.invalidateQueries({ queryKey: foldersKey });
        return folder;
      } catch (error) {
        // Re-read this computer's layout after a conflict or limit error (`F12`).
        void queryClient.invalidateQueries({ queryKey: foldersKey });
        throw error;
      }
    },
    renameFolder: (folderId, name) =>
      write({
        failure: m.session_actions_couldnt_rename_the_folder({}, { locale }),
        request: () =>
          targetComputer
            ? renameSessionFolder(scope, folderId, name, targetComputer)
            : renameSessionFolder(scope, folderId, name),
        optimistic: patched =>
          patchFolders(
            current =>
              current.map(folder => (folder.id === folderId ? { ...folder, name } : folder)),
            patched
          ),
      }),
    deleteFolder: folderId => {
      const update = (sessions: readonly SessionPayload[]) =>
        applyFolderRemoval(sessions, folderId);
      return write({
        failure: m.session_actions_couldnt_delete_the_folder({}, { locale }),
        request: () =>
          targetComputer
            ? deleteSessionFolder(scope, folderId, targetComputer)
            : deleteSessionFolder(scope, folderId),
        optimistic: patched => {
          patchFolders(current => current.filter(folder => folder.id !== folderId), patched);
          patchSessions(update, patched);
        },
        partitionEdit: { update, removedFolder: folders.find(folder => folder.id === folderId) },
      });
    },
    moveFolder: (folderId, delta) => {
      const next = shiftId(
        folders.map(folder => folder.id),
        folderId,
        delta
      );
      if (next) fireAndForget(folderOrderWrite(next));
    },
    reorderFolders: folderIds => fireAndForget(folderOrderWrite(folderIds)),
    moveSession: (sessionId, folderId) => {
      const update = (sessions: readonly SessionPayload[]) =>
        applySessionMove(sessions, sessionId, folderId);
      fireAndForget({
        failure: m.session_actions_couldnt_move_the_session({}, { locale }),
        request: () =>
          targetComputer
            ? moveSessionToFolder(scope, sessionId, folderId, targetComputer)
            : moveSessionToFolder(scope, sessionId, folderId),
        optimistic: patched => patchSessions(update, patched),
        partitionEdit: { update },
      });
    },
    moveSessions: (sessionIds, folderId) => {
      const update = (sessions: readonly SessionPayload[], manual: boolean) =>
        manual
          ? applySessionsMovedFirst(sessions, folderId, sessionIds)
          : applySessionOrder(sessions, folderId, sessionIds);
      return write({
        failure: m.session_actions_couldnt_move_the_sessions({}, { locale }),
        request: () =>
          targetComputer
            ? reorderSessions(scope, folderId, sessionIds, targetComputer)
            : reorderSessions(scope, folderId, sessionIds),
        optimistic: patched => patchSessions(update, patched),
        partitionEdit: { update },
      });
    },
    reorderSessions: (folderId, sessionIds) => {
      const update = (sessions: readonly SessionPayload[]) =>
        applySessionOrder(sessions, folderId, sessionIds);
      fireAndForget({
        failure: m.session_actions_couldnt_reorder_the_sessions({}, { locale }),
        request: () =>
          targetComputer
            ? reorderSessions(scope, folderId, sessionIds, targetComputer)
            : reorderSessions(scope, folderId, sessionIds),
        optimistic: patched => patchSessions(update, patched),
        partitionEdit: { update },
      });
    },
  };
  return { layout, pendingEdits };
}

interface LayoutWrite {
  failure: string;
  request: () => Promise<unknown>;
  optimistic?: (patched: PatchedEntry[]) => void;
  partitionEdit?: PendingSessionLayoutEdit;
}
