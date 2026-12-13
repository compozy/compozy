import { useMutation, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import { ownerDataScope, workspaceSelectorForScope } from "@/systems/workspace";

import { archiveSession } from "../adapters/session-archive-api";
import { stopSession } from "../adapters/session-lifecycle-api";
import { cancelSubagent, type SubagentPayload } from "../adapters/subagent-api";
import { sessionKeys } from "../lib/query-keys";
import { sessionDescendantsOptions } from "../lib/query-options";
import { invalidateWorkspaceSessionCatalog } from "../lib/session-query-invalidation";
import { canHostSideChats, openSideChats } from "../lib/session-side";
import { isSessionSidesQuery, sessionSidesOptions } from "../lib/session-side-query-options";
import { sessionStopAttention } from "../lib/session-stop-attention";
import { sessionSubagentRosterPollOptions } from "../lib/subagent-query-options";
import type { SessionPayload } from "../types";

export type MoveChild = { id: string; title: string } & (
  | { kind: "side"; parentId: string }
  | { kind: "subagent"; subagentId: string }
  | { kind: "session"; unverified: boolean }
);

function blockingSessions(
  parentId: string,
  descendants: readonly SessionPayload[],
  agents: readonly SubagentPayload[]
) {
  const children = new Map<string, MoveChild>();
  for (const child of descendants) {
    if (child.archived_at || child.state === "stopped") continue;
    children.set(child.id, {
      kind: "session",
      id: child.id,
      title: child.name || child.id,
      unverified: sessionStopAttention(child) !== null,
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
      title: row.title || child?.title || "Subagent",
    });
  }
  return [...children.values()];
}

export function useSessionMoveChildren(
  source: SessionPayload,
  computerId: ComputerId,
  refresh: () => Promise<unknown>
) {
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
      title: side.name || "Side chat",
    }))
  );
  children.push(...blockingSessions(id, sessions, agents.data?.subagents ?? []));
  const close = useMutation({
    mutationFn: async (child: MoveChild) => {
      if (child.kind === "side") {
        await archiveSession(workspace, child.id, profile, undefined, true, undefined, computerId);
      } else if (child.kind === "subagent") {
        await cancelSubagent(workspace, child.subagentId, profile, "", computerId);
      } else {
        const result = await stopSession(workspace, child.id, profile, { wait: true }, computerId);
        if (!result.verified || result.state !== "stopped")
          throw new Error("Couldn’t verify that this session stopped. Retry the stop.");
      }
    },
    onSettled: async (_data, error, child) => {
      const keys = sessionKeys.forComputer(computerId);
      await Promise.all([
        client.invalidateQueries({ queryKey: tree.queryKey }),
        client.invalidateQueries({ queryKey: keys.detail(workspace, child.id) }),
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
