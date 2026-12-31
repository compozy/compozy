import { isCancelledError, type Query, type QueryClient } from "@tanstack/react-query";
import type { ComputerId } from "@/lib/computer-scope";
import { rereadWithoutAbort } from "@/lib/reread-without-abort";

import { agentKeys } from "@/systems/agent";
import { dashboardKeys } from "@/systems/dashboard";
import { notificationKeys } from "@/systems/notifications";
import { sessionKeys } from "./query-keys";
import { queryKeyHasScope } from "./session-query-policy";
import { sessionSubagentRosterPollOptions } from "./subagent-query-options";
import { applySubagentsSnapshot, type SubagentRoster } from "./subagent-roster";

interface SeenTarget {
  computerId?: ComputerId;
  workspaceId?: string;
  sessionId?: string;
  parentId?: string;
}

// A live roster has no query function that reads the server. Refresh it with the existing
// complete catalog read. A newer stream snapshot or a reconnect owns its own data.
async function refreshRoster(
  client: QueryClient,
  workspace: string,
  parent: string,
  computerId?: ComputerId
) {
  const keys = sessionKeys.forComputer(computerId);
  const key = keys.subagentRoster(workspace, parent);
  const before = client.getQueryData<SubagentRoster>(key);
  if (!before || before.snapshotPending || !before.rows.length) return;
  const poll = sessionSubagentRosterPollOptions(workspace, parent, computerId);
  try {
    await client.cancelQueries({ queryKey: poll.queryKey, exact: true });
    const page = await client.fetchQuery(poll);
    if (client.getQueryData(key) === before)
      client.setQueryData(
        key,
        applySubagentsSnapshot({ session_id: parent, subagents: page.subagents })
      );
  } catch (error) {
    if (isCancelledError(error)) return;
    // The cold paged reader takes over until the stream confirms a complete roster.
    if (client.getQueryData(key) === before)
      client.setQueryData(key, { ...before, snapshotPending: true });
  }
}

export async function invalidateSessionAttention(
  client: QueryClient,
  { computerId, workspaceId, sessionId, parentId }: SeenTarget
) {
  const keys = sessionKeys.forComputer(computerId);
  const roots = [
    keys.attentionSummary(),
    notificationKeys.attentionRoot(),
    dashboardKeys.overviewRoot(),
    agentKeys.forComputer(computerId).instances(),
    ...(workspaceId ? [keys.workspaceLists(workspaceId), keys.workspaceLists("")] : [keys.lists()]),
  ];
  const rosterReads: (() => Promise<void>)[] = [];
  const ids = new Set([sessionId, parentId].filter(Boolean));
  const matches = (id: string) => !sessionId || ids.has(id);
  const resources = client.getQueryCache().findAll({ queryKey: keys.all });
  const reads = new Set(
    resources.filter(query => {
      const key = query.queryKey;
      if (queryKeyHasScope(key, keys.byIdAll())) return matches(String(key[keys.byIdAll().length]));
      const [, ws, , id] = key.slice(keys.all.length);
      if (typeof ws !== "string" || typeof id !== "string" || (workspaceId && ws !== workspaceId))
        return false;
      const detail = keys.detail(ws, id);
      if (!queryKeyHasScope(key, detail)) return false;
      if (queryKeyHasScope(key, keys.subagentRoster(ws, id))) {
        const roster = query.state.data as SubagentRoster | undefined;
        if (!matches(id) && !roster?.rows.some(row => row.child_session_id === sessionId))
          return false;
        if (query.getObserversCount() > 0)
          rosterReads.push(() => refreshRoster(client, ws, id, computerId));
        return true;
      }
      return (
        matches(id) &&
        (key.length === detail.length ||
          queryKeyHasScope(key, keys.subagents(ws, id)) ||
          queryKeyHasScope(key, keys.subagentRosterPoll(ws, id)))
      );
    })
  );
  const filters = {
    predicate: (query: Query) =>
      reads.has(query) || roots.some(root => queryKeyHasScope(query.queryKey, root)),
  };
  // An invalidation joins a first load, which can still answer with the alert. One read follows it.
  const firstLoads = new Set(
    client
      .getQueryCache()
      .findAll(filters)
      .filter(({ state }) => state.data === undefined && state.fetchStatus !== "idle")
  );
  const followed =
    firstLoads.size > 0 &&
    rereadWithoutAbort(client, { predicate: query => firstLoads.has(query) });
  const refresh = client.invalidateQueries(filters);
  await Promise.all([refresh, followed, ...rosterReads.map(read => read())]);
}
