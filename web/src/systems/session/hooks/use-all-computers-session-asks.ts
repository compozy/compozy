import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { useComputers, type ScopedComputerFailureItem } from "@/systems/computers";
import { useProfileReadScopeParams } from "@/systems/profiles";

import { sessionAsks, type SessionAsk } from "../lib/session-asks";
import { sessionCatalogFirstPageOptions } from "../lib/session-catalog-options";
import {
  SESSION_LIST_NEEDS_YOU_LIMIT,
  sessionListNeedsYouFilters,
} from "../lib/session-list-needs-you";
import type { SessionListFilters } from "../types";
import { useRemoteSessionsFanout } from "./use-remote-sessions-fanout";

/** A subagent and a child session can ask too. */
const ASKING_SESSIONS: SessionListFilters = sessionListNeedsYouFilters({
  children: "include",
  subagents: "include",
});

const REMOTE_ASKING_SESSIONS: SessionListFilters = { ...ASKING_SESSIONS, all_profiles: true };

export interface AllComputersSessionAsks {
  /** Asks of one computer stay together. An ask of a computer without a link has no choices. */
  asks: readonly SessionAsk[];
  /** A computer did not answer yet, so the list can grow. */
  loading: boolean;
  /** Computers whose asks are absent from the list, each with its retry. */
  failedComputers: readonly ScopedComputerFailureItem[];
  /** A computer has more sessions than one page, so the list is not complete. */
  capped: boolean;
}

function withoutChoices({ choices: _choices, ...ask }: SessionAsk): SessionAsk {
  return ask;
}

/**
 * The asks that stop a session, on this computer and on each connected one. It reuses the
 * `Needs you` catalog reads, so the catalog streams and the remote poll keep it current. This
 * computer follows the profile view of the window and the other computers show all their profiles.
 * An optional question does not stop its session: read it with `sessionAsks` from the session row.
 */
export function useAllComputersSessionAsks({
  enabled = true,
}: { enabled?: boolean } = {}): AllComputersSessionAsks {
  const locale = useLocale();
  const lens = useProfileReadScopeParams();
  const { enabledComputers, localView } = useComputers({ enabled, passive: true });
  const local = useQuery({
    ...sessionCatalogFirstPageOptions({ ...ASKING_SESSIONS, ...lens }),
    enabled,
  });
  const remote = useRemoteSessionsFanout({ enabled, filters: REMOTE_ASKING_SESSIONS });

  const connected = new Set<string>();
  for (const computer of enabledComputers) {
    if (computer.status === "connected") connected.add(computer.id);
  }
  const asks = (local.data?.sessions ?? []).flatMap(session =>
    sessionAsks(session, LOCAL_COMPUTER_ID, locale)
  );
  const rowsByComputer = new Map<string, number>();
  for (const row of remote.remoteSessions) {
    rowsByComputer.set(row.computerId, (rowsByComputer.get(row.computerId) ?? 0) + 1);
    const rowAsks = sessionAsks(row.session, row.computerId, locale);
    asks.push(...(connected.has(row.computerId) ? rowAsks : rowAsks.map(withoutChoices)));
  }

  const failedComputers = [...remote.failedComputers];
  if (local.isError && !local.data) {
    failedComputers.unshift({
      id: LOCAL_COMPUTER_ID,
      name: localView.name,
      retry: () => {
        void local.refetch();
      },
    });
  }
  return {
    asks,
    loading: local.isLoading || remote.loadingComputers.length > 0,
    failedComputers,
    capped:
      Boolean(local.data?.page.has_more) ||
      [...rowsByComputer.values()].some(count => count >= SESSION_LIST_NEEDS_YOU_LIMIT),
  };
}
