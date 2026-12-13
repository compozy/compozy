import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import { ownerDataScope, workspaceSelectorForScope } from "@/systems/workspace";

import { archiveSession } from "../adapters/session-archive-api";
import { cancelSubagent } from "../adapters/subagent-api";
import { sessionKeys } from "../lib/query-keys";
import { invalidateWorkspaceSessionCatalog } from "../lib/session-query-invalidation";
import { openSideChats } from "../lib/session-side";
import { isSessionSidesQuery, sessionSidesOptions } from "../lib/session-side-query-options";
import { sessionSubagentRosterPollOptions } from "../lib/subagent-query-options";
import type { SessionPayload } from "../types";

type MoveChild = { kind: "side" | "subagent"; id: string; title: string };

export function useSessionMoveChildren(
  source: SessionPayload,
  computerId: ComputerId,
  refresh: () => Promise<unknown>
) {
  const { id, profile_name: profile } = source;
  const workspace = workspaceSelectorForScope(ownerDataScope(source.workspace_id));
  const client = useQueryClient();
  const sides = useQuery({
    ...sessionSidesOptions(workspace, id, { computerId }),
    staleTime: 0,
    retry: false,
  });
  const roster = sessionSubagentRosterPollOptions(workspace, id, computerId);
  const agents = useQuery(roster);
  const children: MoveChild[] = openSideChats(sides.data ?? []).map(side => ({
    kind: "side",
    id: side.id,
    title: side.name || "Side chat",
  }));
  for (const row of agents.data?.subagents ?? []) {
    if (
      row.origin !== "delegated" ||
      row.archived_at ||
      !row.child_session_id ||
      row.parent_session_id !== id ||
      row.child_activity === "stopped"
    ) {
      continue;
    }
    children.push({ kind: "subagent", id: row.subagent_id, title: row.title || "Subagent" });
  }
  const close = useMutation({
    mutationFn: async (child: MoveChild) => {
      if (child.kind === "side") {
        await archiveSession(workspace, child.id, profile, undefined, true, undefined, computerId);
      } else {
        await cancelSubagent(workspace, child.id, profile, "", computerId);
      }
    },
    onSettled: async (_data, _error, child) => {
      const keys = sessionKeys.forComputer(computerId);
      const queries =
        child.kind === "side"
          ? [
              client.invalidateQueries({
                predicate: query => isSessionSidesQuery(query.queryKey, id, computerId),
              }),
              client.invalidateQueries({ queryKey: keys.detail(workspace, child.id) }),
            ]
          : [
              client.invalidateQueries({ queryKey: roster.queryKey }),
              client.invalidateQueries({ queryKey: keys.subagents(workspace, id) }),
            ];
      await Promise.all([
        ...queries,
        invalidateWorkspaceSessionCatalog(client, workspace, computerId),
        refresh(),
      ]);
    },
  });
  return {
    children,
    close,
    fetching: sides.isFetching || agents.isFetching,
    failed: sides.isError || agents.isError,
  };
}
