import { useQueries } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import type { WorkspaceBadgeIdentity } from "@/systems/workspace";

import { sessionFoldersOptions, workspaceLayoutOptions } from "../lib/session-catalog-options";
import { sessionRowLocation, type SessionRowLocationOf } from "../lib/session-row-location";
import { sessionComputerOf } from "../lib/session-row-ref";
import type { SessionPayload } from "../types";

interface FolderScope {
  computerId: ComputerId;
  workspaceId: string;
  profile: string;
}

interface LayoutScope {
  computerId: ComputerId;
  profile: string;
}

const scopeKey = (...parts: string[]) => JSON.stringify(parts);

function distinct<T>(items: readonly T[], keyOf: (item: T) => string): T[] {
  return [...new Map(items.map(item => [keyOf(item), item])).values()];
}

/**
 * The Pinned rows' location lines (#2136), from reads the list already makes: the session
 * folders of each pin's project and the project folders of its profile, on its own computer.
 * Project folders are read only where the project shows (`badgeOf`, All projects). A computer
 * that is offline or that this window cannot operate (`readable` false for its pins) is never
 * asked: its lines keep what the cache already holds, as `useSessionFolders` does (F10, F11). A
 * folder still loading or unreadable is simply absent from the line.
 */
export function usePinnedSessionLocations(
  sessions: readonly SessionPayload[],
  badgeOf: ((session: SessionPayload) => WorkspaceBadgeIdentity) | undefined,
  readable: (session: SessionPayload) => boolean = () => true
): SessionRowLocationOf {
  const closed = new Set(
    sessions.flatMap(session => (readable(session) ? [] : [sessionComputerOf(session)]))
  );
  const folderScopes = distinct(
    sessions.flatMap((session): FolderScope[] =>
      session.folder_id && session.workspace_id
        ? [
            {
              computerId: sessionComputerOf(session),
              workspaceId: session.workspace_id,
              profile: session.profile_name,
            },
          ]
        : []
    ),
    scope => scopeKey(scope.computerId, scope.workspaceId, scope.profile)
  );
  const layoutScopes = badgeOf
    ? distinct(
        sessions.map((session): LayoutScope => ({
          computerId: sessionComputerOf(session),
          profile: session.profile_name,
        })),
        scope => scopeKey(scope.computerId, scope.profile)
      )
    : [];
  const folderReads = useQueries({
    queries: folderScopes.map(scope => ({
      ...sessionFoldersOptions(
        { workspaceId: scope.workspaceId, profile: scope.profile },
        scope.computerId
      ),
      enabled: !closed.has(scope.computerId),
    })),
  });
  const layoutReads = useQueries({
    queries: layoutScopes.map(scope => ({
      ...workspaceLayoutOptions(scope.profile, scope.computerId),
      enabled: !closed.has(scope.computerId),
    })),
  });

  // Folder ids are unique per computer; project placements are per computer and profile.
  const sessionFolders = new Map<string, string>();
  folderScopes.forEach((scope, index) => {
    for (const folder of folderReads[index]?.data ?? []) {
      sessionFolders.set(scopeKey(scope.computerId, folder.id), folder.name);
    }
  });
  const workspaceFolders = new Map<string, string>();
  layoutScopes.forEach((scope, index) => {
    const layout = layoutReads[index]?.data;
    if (!layout) return;
    const names = new Map(layout.folders.map(folder => [folder.id, folder.name]));
    for (const placement of layout.placements) {
      const name = placement.folder_id ? names.get(placement.folder_id) : undefined;
      if (name) {
        workspaceFolders.set(
          scopeKey(scope.computerId, scope.profile, placement.workspace_id),
          name
        );
      }
    }
  });

  return session => {
    const computerId = sessionComputerOf(session);
    return sessionRowLocation({
      project: badgeOf?.(session),
      workspaceFolder: workspaceFolders.get(
        scopeKey(computerId, session.profile_name, session.workspace_id ?? "")
      ),
      sessionFolder: session.folder_id
        ? sessionFolders.get(scopeKey(computerId, session.folder_id))
        : undefined,
    });
  };
}
