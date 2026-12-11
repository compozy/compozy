import type { ReactNode } from "react";

import { threadVisibleOrder, type SessionThreadModel } from "../../lib/session-list-threads";
import { sessionRowKeyFor } from "../../lib/session-row-ref";
import type { SessionThreadFoldSet } from "../../lib/session-sidebar-scope";
import type { SessionPayload } from "../../types";
import { SessionCatalogMetadataProvider } from "../session-catalog-metadata-provider";

/** Share the board's catalog readers per list, without opening scopes hidden by a fold. */
export function SessionListThreadCatalog({
  threads,
  collapsedThreads,
  children,
}: {
  threads: readonly SessionThreadModel[];
  collapsedThreads: SessionThreadFoldSet;
  children: ReactNode;
}) {
  const sessions: SessionPayload[] = [];
  for (const thread of threads) {
    sessions.push(thread.session);
    if (thread.childSessions.length === 0) continue;
    const visible = new Set(threadVisibleOrder([thread], collapsedThreads));
    for (const child of thread.childSessions) {
      if (visible.has(sessionRowKeyFor(child))) sessions.push(child);
    }
  }
  return (
    <SessionCatalogMetadataProvider sessions={sessions}>{children}</SessionCatalogMetadataProvider>
  );
}
