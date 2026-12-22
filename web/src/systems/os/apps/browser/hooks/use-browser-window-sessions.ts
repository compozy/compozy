import { useLocale } from "@compozy/i18n/react";
import { hashKey, useQueries, useQuery } from "@tanstack/react-query";
import { shallowEqual } from "@xstate/store";
import { useEffect, useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import { browserQueries, type BrowserScope } from "@/systems/browser";
import {
  getSessionDisplayTitle,
  sessionScopedDetailOptions,
  useSessionCatalog,
} from "@/systems/session";
import { focusedWorkspaceSelector, USER_SCOPE_SELECTOR, type DataScope } from "@/systems/workspace";

import { useAttentionJump } from "../../../hooks/use-attention-jump";
import { useDesktop } from "../../../hooks/use-desktop";
import { matchSessionInstance } from "../../../lib/app-catalog";
import { sessionWindowRouteComputer } from "../../../lib/session-window-identity";

export function useServerSessions(scope: BrowserScope, enabled: boolean) {
  // Start owns discovery. Observe its cache without starting a second refresh interval.
  const servers = useQuery({
    ...browserQueries.servers(scope),
    enabled: false,
    subscribed: enabled,
  });
  const ids = new Set<string>();
  if (enabled) {
    for (const server of servers.data?.servers ?? []) {
      if (server.session_id) ids.add(server.session_id);
    }
  }
  return useScopedSessions(scope, ids);
}

export function useTabSessions(scope: BrowserScope, readOnly: boolean, tabId = "") {
  // The page and sign-in banner own these reads. Observe only their session references.
  const tabOptions = browserQueries.tab(scope, tabId);
  const control = useQuery({
    ...tabOptions,
    enabled: false,
    subscribed: Boolean(tabId),
    select: tab => tab.control,
  }).data;
  const requestId = readOnly ? "" : (control?.login_req_id ?? "");
  const requester = useQuery({
    ...browserQueries.login(scope, tabId, requestId),
    enabled: false,
    subscribed: Boolean(requestId),
    select: request => (request.status === "pending" ? request.session_id : undefined),
  }).data;
  const owner = control?.owner ?? "";
  const key = hashKey([...tabOptions.queryKey, readOnly]);
  const [driver, setDriver] = useState({ key, owner, paused: "" });
  let paused = driver.paused;
  if (driver.key !== key || driver.owner !== owner) {
    const takeover = !readOnly && driver.key === key && owner.startsWith("human:");
    paused =
      takeover && driver.owner.startsWith("agent:") ? driver.owner.slice("agent:".length) : "";
    setDriver({ key, owner, paused });
  }
  const ids = new Set<string>();
  if (tabId && owner.startsWith("agent:")) ids.add(owner.slice("agent:".length));
  if (tabId && requestId && requester) ids.add(requester);
  // Keep the in-flight detail request observed across takeover without starting another read.
  return useScopedSessions(scope, ids, paused);
}

function useScopedSessions(scope: BrowserScope, ids: Set<string>, paused = "") {
  const locale = useLocale();
  const { workspaceId, profile, computerId } = scope;
  const sessions = paused && !ids.has(paused) ? [...ids, paused] : [...ids];
  const details = useQueries({
    queries: (workspaceId && profile ? sessions : []).map(id =>
      sessionScopedDetailOptions(
        id,
        { profile: profile ?? "" },
        { computerId, liveTail: false, enabled: ids.has(id) }
      )
    ),
  });
  return details.flatMap(({ data, isError }) =>
    data &&
    !isError &&
    (workspaceId === "global" || (data.workspace_id || USER_SCOPE_SELECTOR) === workspaceId)
      ? [{ id: data.id, title: getSessionDisplayTitle(data, undefined, locale) }]
      : []
  );
}

export function useBrowserSessions(
  workspace: DataScope | null,
  profile: string,
  computerId: ComputerId,
  enabled: boolean
) {
  const locale = useLocale();
  const jump = useAttentionJump();
  const workspaceId = focusedWorkspaceSelector(workspace);
  const catalog = useSessionCatalog(
    workspace,
    { archive: "exclude", limit: 100 },
    enabled && Boolean(workspaceId),
    { computerId, facets: false, lens: { profile } }
  );
  const { hasMore, paging, failed, loadMore } = catalog;
  useEffect(() => {
    if (enabled && workspaceId && hasMore && !paging && !failed) loadMore();
  }, [enabled, workspaceId, hasMore, paging, failed, loadMore]);

  const recent = useDesktop(state => {
    const ids: string[] = [];
    for (const id of state.client?.focusOrder ?? []) {
      const win = state.windows[id];
      if (win?.app !== "session" || sessionWindowRouteComputer(win.route) !== computerId) continue;
      const sessionId = matchSessionInstance(win.route.pathname);
      if (sessionId) ids.push(sessionId);
    }
    return ids;
  }, shallowEqual);
  const candidates = catalog.placeholder ? [] : catalog.sessions;
  const open = new Set(recent);
  const sessions = candidates.flatMap(session =>
    session.state === "active" || session.state === "starting" || open.has(session.id)
      ? [{ id: session.id, title: getSessionDisplayTitle(session, undefined, locale) }]
      : []
  );
  const targetSessionId = recent.find(id => sessions.some(session => session.id === id));
  function onOpenSession(sessionId: string, owner?: string) {
    const workspace = owner ?? workspaceId;
    jump({
      sessionId,
      workspaceId: workspace === USER_SCOPE_SELECTOR ? "" : workspace,
      computerId,
      agentName: candidates.find(session => session.id === sessionId)?.agent_name,
    });
  }
  return { sessions, targetSessionId, onOpenSession };
}

/** The name of the session that a Browser belongs to, once it is known. */
export function useHomeSessionTitle(scope: BrowserScope, sessionId: string): string | undefined {
  return useScopedSessions(scope, new Set(sessionId ? [sessionId] : []))[0]?.title;
}
