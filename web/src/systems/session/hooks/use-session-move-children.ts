import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import { ownerDataScope, workspaceSelectorForScope } from "@/systems/workspace";

import { archiveSession } from "@/systems/session/adapters/session-archive-api";
import { deleteSession, stopSession } from "@/systems/session/adapters/session-lifecycle-api";
import { cancelSubagent, type SubagentPayload } from "@/systems/session/adapters/subagent-api";
import { sessionKeys } from "@/systems/session/lib/query-keys";
import { sessionDescendantsOptions } from "@/systems/session/lib/query-options";
import type { MoveChild } from "@/systems/session/lib/session-move-view";
import { invalidateWorkspaceSessionCatalog } from "@/systems/session/lib/session-query-invalidation";
import { canHostSideChats, openSideChats } from "@/systems/session/lib/session-side";
import {
  isSessionSidesQuery,
  sessionSidesOptions,
} from "@/systems/session/lib/session-side-query-options";
import { sessionStopAttention } from "@/systems/session/lib/session-stop-attention";
import { sessionSubagentRosterPollOptions } from "@/systems/session/lib/subagent-query-options";
import type { SessionPayload } from "@/systems/session/types";

function blockingSessions(
  parentId: string,
  descendants: readonly SessionPayload[],
  agents: readonly SubagentPayload[],
  locale: Locale
) {
  const children = new Map<string, MoveChild>();
  for (const child of descendants) {
    const unverified = sessionStopAttention(child) !== null;
    if (
      child.archived_at ||
      child.state === "stopped" ||
      (child.state === "orphaned" && !unverified)
    )
      continue;
    children.set(child.id, {
      kind: "session",
      id: child.id,
      title: child.name || child.id,
      unverified,
      orphaned: child.state === "orphaned",
    });
  }
  // Direct delegations have their own cancellation protocol. A failed stop needs
  // a settled stop retry even when the delegation itself has already completed.
  for (const row of agents) {
    if (
      row.origin !== "delegated" ||
      row.archived_at ||
      !row.child_session_id ||
      row.parent_session_id !== parentId ||
      row.child_activity === "stopped"
    )
      continue;
    const child = children.get(row.child_session_id);
    if (child?.kind === "session" && child.unverified) continue;
    children.set(row.child_session_id, {
      kind: "subagent",
      id: row.child_session_id,
      subagentId: row.subagent_id,
      title: row.title || child?.title || m.session_actions_subagent({}, { locale }),
    });
  }
  return [...children.values()];
}

export function useSessionMoveChildren(
  source: SessionPayload,
  computerId: ComputerId,
  refresh: () => Promise<unknown>
) {
  const locale = useLocale();

  const { id, profile_name: profile } = source;
  const workspace = workspaceSelectorForScope(ownerDataScope(source.workspace_id));
  const client = useQueryClient();
  const tree = sessionDescendantsOptions(source, computerId);
  const descendants = useQuery({ ...tree, retry: false });
  const sessions = descendants.data ?? [];
  // The public tree hides side chats. Read them through their owning sessions.
  const hosts = [source, ...sessions.filter(canHostSideChats)];
  const sides = useQueries({
    queries: hosts.map(host => ({
      ...sessionSidesOptions(workspace, host.id, { computerId }),
      staleTime: 0,
      retry: false,
    })),
  });
  const roster = sessionSubagentRosterPollOptions(workspace, id, computerId);
  const agents = useQuery(roster);
  const children: MoveChild[] = sides.flatMap((query, index) =>
    openSideChats(query.data ?? []).map(side => ({
      kind: "side" as const,
      id: side.id,
      parentId: hosts[index]?.id ?? id,
      title: side.name || m.session_actions_side_chat({}, { locale }),
    }))
  );
  children.push(...blockingSessions(id, sessions, agents.data?.subagents ?? [], locale));
  const close = useMutation({
    mutationFn: async (child: MoveChild) => {
      if (child.kind === "side") {
        await archiveSession(workspace, child.id, profile, undefined, true, undefined, computerId);
      } else if (child.kind === "subagent") {
        await cancelSubagent(workspace, child.subagentId, profile, "", computerId);
      } else if (child.orphaned) {
        await deleteSession(workspace, child.id, profile, undefined, undefined, computerId);
      } else {
        const result = await stopSession(workspace, child.id, profile, { wait: true }, computerId);
        if (!result.verified || result.state !== "stopped")
          throw new Error(
            m.session_actions_couldnt_verify_that_this_session_stopped_retry_the({}, { locale })
          );
      }
    },
    onSettled: async (_data, error, child) => {
      const keys = sessionKeys.forComputer(computerId);
      await Promise.all([
        client.invalidateQueries({ queryKey: tree.queryKey }),
        client.invalidateQueries({ queryKey: keys.detail(workspace, child.id) }),
        error || child.kind !== "session" || !child.orphaned
          ? undefined
          : client.removeQueries({ queryKey: keys.byIdRoot(child.id) }),
        child.kind === "side"
          ? client.invalidateQueries({
              predicate: query => isSessionSidesQuery(query.queryKey, child.parentId, computerId),
            })
          : client.invalidateQueries({ queryKey: roster.queryKey }),
        client.invalidateQueries({ queryKey: keys.subagents(workspace, id) }),
        invalidateWorkspaceSessionCatalog(client, workspace, computerId),
        error ? undefined : refresh(),
      ]);
    },
  });
  const reads = [descendants, agents, ...sides];
  return {
    children,
    close,
    fetching: reads.some(query => query.isFetching),
    failed: reads.some(query => query.isError),
  };
}
