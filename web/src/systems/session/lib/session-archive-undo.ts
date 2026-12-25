import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_actions";
import type { QueryClient } from "@tanstack/react-query";

import { isRemoteComputerId } from "@/lib/computer-scope";
import { ownerDataScope, workspaceSelectorForScope } from "@/systems/workspace";

import { unarchiveSession } from "../adapters/session-api";
import { returnDepartedSessions } from "../stores/session-departures-store";
import type { SessionPayload } from "../types";
import { runSessionBatch, type SessionBatchResult } from "./session-batch";
import { isSubagentSession } from "./session-hierarchy";
import { rereadSessionMutationQueries } from "./session-query-invalidation";
import { sessionComputerOf, sessionRowKeyFor } from "./session-row-ref";
import { isSessionRunning } from "./session-running";
import { readArchivedDescendants, type SessionTrees } from "./session-tree";

/** What one archive took: the sessions, and the trees when the operator included the children. */
export interface SessionArchiveReceipt {
  sessions: readonly SessionPayload[];
  trees?: SessionTrees;
}

function includedChildren({ sessions, trees }: SessionArchiveReceipt): SessionPayload[] {
  if (!trees) return [];
  return sessions.flatMap(session => trees.get(sessionRowKeyFor(session)) ?? []);
}

/** The part Undo cannot give back: the archive stopped the work, and Undo does not start it. */
export function sessionArchiveUndoNote(
  receipt: SessionArchiveReceipt,
  locale: Locale
): string | undefined {
  const children = includedChildren(receipt).filter(child => !child.archived_at);
  const taken = [...receipt.sessions, ...children];
  if (!taken.some(isSessionRunning)) return undefined;
  return taken.length === 1
    ? m.session_actions_undo_restores_it_stopped({}, { locale })
    : m.session_actions_undo_restores_them_stopped({}, { locale });
}

function depth(session: SessionPayload): number {
  return session.lineage?.spawn_depth ?? 0;
}

function workspaceOf(session: SessionPayload): string {
  return workspaceSelectorForScope(ownerDataScope(session.workspace_id));
}

/**
 * Restores what an archive took, a parent before its children. The daemon restores a subagent with
 * its parent, and a child that was archived before stays archived. It calls the daemon directly,
 * because the window that archived the session can be closed by now.
 */
export async function undoSessionArchive(
  queryClient: QueryClient,
  receipt: SessionArchiveReceipt
): Promise<{ results: SessionBatchResult[]; sessions: SessionPayload[] }> {
  const children = includedChildren(receipt).filter(child => !isSubagentSession(child));
  const archived = await readArchivedDescendants(queryClient, children);
  const byKey = new Map(
    [...receipt.sessions, ...archived]
      .sort((a, b) => depth(a) - depth(b))
      .map(session => [sessionRowKeyFor(session), session] as const)
  );
  const sessions = [...byKey.values()];
  returnDepartedSessions(sessions);
  const results = await runSessionBatch({
    action: "unarchive",
    ids: [...byKey.keys()],
    previous: [],
    sessions,
    execute: key => {
      const session = byKey.get(key)!;
      const computerId = sessionComputerOf(session);
      return isRemoteComputerId(computerId)
        ? unarchiveSession(
            workspaceOf(session),
            session.id,
            session.profile_name,
            undefined,
            computerId
          )
        : unarchiveSession(workspaceOf(session), session.id, session.profile_name);
    },
    onProgress: () => {},
  });
  for (const session of sessions) {
    void rereadSessionMutationQueries(
      queryClient,
      workspaceOf(session),
      [session.id],
      sessionComputerOf(session)
    );
  }
  return { results, sessions };
}
