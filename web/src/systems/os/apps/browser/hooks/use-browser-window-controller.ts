import { useLocale } from "@compozy/i18n/react";
import { useBrowserWindowPreferences } from "./use-browser-window-preferences";
import { shallowEqual } from "@xstate/store";
import { hashKey, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { browserQueries, type BrowserScope, type BrowserWindowOptions } from "@/systems/browser";
import { useProfileReadScope } from "@/systems/profiles";
import {
  getSessionDisplayTitle,
  sessionScopedDetailOptions,
  useSessionCatalog,
  useSessionCreateActions,
} from "@/systems/session";
import { useThemePreference } from "@/systems/theme";
import {
  focusedWorkspaceSelector,
  type DataScope,
  useActiveWorkspace,
  useWindowDataWorkspace,
  useWindowBindingSearch,
  USER_SCOPE_SELECTOR,
} from "@/systems/workspace";

import { useAttentionJump } from "../../../hooks/use-attention-jump";
import { useDesktop } from "../../../hooks/use-desktop";
import { useOsShell } from "../../../hooks/use-os-shell";
import { matchBrowserInstance, matchSessionInstance } from "../../../lib/app-catalog";
import { browserTabTarget } from "../../../lib/browser-open-target";
import { sessionWindowRouteComputer } from "../../../lib/session-window-identity";

function browserWindowMode(
  pathname: string,
  search?: Record<string, unknown>
): Pick<BrowserWindowOptions, "mode" | "tabId" | "journalKind"> {
  const tabId = matchBrowserInstance(pathname);
  if (tabId) return { mode: "tab", tabId };
  if (pathname !== "/browser/journal") return { mode: "start" };
  return {
    mode: "journal",
    tabId: typeof search?.tabId === "string" ? search.tabId : undefined,
    journalKind: typeof search?.journalKind === "string" ? search.journalKind : undefined,
  };
}

function useBrowserWindowScope(windowId: string) {
  const route = useDesktop(state => state.windows[windowId]?.route);
  const computerId = sessionWindowRouteComputer(route);
  const view = browserWindowMode(route?.pathname ?? "/browser", route?.search);
  const windowScope = useWindowDataWorkspace();
  const { dataScope, pending, workspaces } = useActiveWorkspace();
  const global = dataScope?.kind === "all" || windowScope?.kind === "all";
  const workspace = windowScope?.kind === "all" ? null : windowScope;
  const workspaceId =
    global && view.mode !== "tab" ? "global" : focusedWorkspaceSelector(workspace);
  const binding = useWindowBindingSearch();
  const search = {
    ...(global ? {} : binding),
    ...(isRemoteComputerId(computerId) ? { computer: computerId } : {}),
  };
  const { destination: profile, aggregate } = useProfileReadScope();
  const scope = { workspaceId, computerId, profile };
  return {
    scope,
    view,
    global,
    search,
    pending,
    workspace,
    aggregate,
    projectNames: global
      ? Object.fromEntries((workspaces ?? []).map(project => [project.id, project.name]))
      : undefined,
  };
}

function useStaticBrowserWindows(
  global: boolean,
  computerId: ComputerId,
  workspaceId: string,
  search: ReturnType<typeof useBrowserWindowScope>["search"]
) {
  const { coordinator, manager } = useOsShell();
  const staticWindows = useDesktop(state => {
    const ids: Record<string, string> = {};
    for (const win of Object.values(state.windows)) {
      if (win.app !== "browser" || sessionWindowRouteComputer(win.route) !== computerId) continue;
      if (
        global
          ? win.route.search.workspace
          : (win.route.search.workspace ?? workspaceId) !== workspaceId
      )
        continue;
      if (win.route.pathname === "/browser" || win.route.pathname === "/browser/journal")
        ids[win.route.pathname] = win.id;
    }
    return ids;
  }, shallowEqual);
  function openStatic(pathname: string, tabId?: string, journalKind?: string) {
    const existing = staticWindows[pathname];
    const target = {
      pathname,
      search: { ...search, ...(tabId && { tabId }), ...(journalKind && { journalKind }) },
    };
    if (existing) {
      if (pathname === "/browser/journal") manager.navigateWindow(existing, target, "replace");
      void coordinator.userFocus(existing);
      return;
    }
    void coordinator.userOpen({
      app: "browser",
      route: target,
      instanceKey: [
        computerId,
        global ? "global" : workspaceId,
        pathname === "/browser" ? "start" : "journal",
      ].join(":"),
    });
  }
  return openStatic;
}

function useBrowserTabOpener({
  scope,
  global,
  search,
  aggregate,
}: ReturnType<typeof useBrowserWindowScope>): BrowserWindowOptions["onOpenTab"] {
  const { coordinator } = useOsShell();
  const client = useQueryClient();
  const { workspaceId } = scope;
  return (tabId, owner) => {
    const ownerId = owner ?? (workspaceId === "global" ? undefined : workspaceId);
    const target = browserTabTarget(
      tabId,
      global && ownerId ? { ...search, workspace: ownerId } : search
    );
    if (!target) return;
    const tabs = browserQueries.tabs(scope).queryKey;
    const saved = client
      .getQueryData(tabs)
      ?.pages.some(page => page.tabs?.some(tab => tab.tab_id === tabId && tab.state === "dormant"));
    if (saved && !aggregate && ownerId) {
      // A selection in Start or Journal also resumes an already mounted window.
      void client.prefetchQuery({
        ...browserQueries.tab({ ...scope, workspaceId: ownerId }, tabId),
        staleTime: 0,
      });
    }
    void coordinator.userOpen(target);
  };
}

export function useBrowserWindowController(windowId: string) {
  const { coordinator } = useOsShell();
  const windowScope = useBrowserWindowScope(windowId);
  const { scope, view, global, search, pending, workspace, aggregate, projectNames } = windowScope;
  const onOpenTab = useBrowserTabOpener(windowScope);
  const { workspaceId, computerId, profile } = scope;
  const openStatic = useStaticBrowserWindows(global, computerId, workspaceId, search);
  const { openForAgent } = useSessionCreateActions();
  const { resolvedTheme } = useThemePreference();
  const preferences = useBrowserWindowPreferences(computerId, Boolean(workspaceId) && !aggregate);
  const focused = useDesktop(state => state.focusedId === windowId);
  const visible = useDesktop(state => state.windows[windowId]?.shown ?? false);
  const [annotationTab, setAnnotationTab] = useState<string>();
  const serverSessions = useServerSessions(scope, view.mode === "start" && !aggregate);
  // Even in All profiles, the tab GET uses the window's concrete destination profile.
  const tabSessions = useTabSessions(
    scope,
    aggregate,
    view.mode === "tab" ? view.tabId : undefined
  );
  const { sessions, targetSessionId, onOpenSession } = useBrowserSessions(
    workspace,
    profile,
    computerId,
    !aggregate && view.mode === "tab" && Boolean(annotationTab) && annotationTab === view.tabId
  );
  return {
    ...scope,
    ...view,
    projectNames,
    loadingScope: pending,
    ...preferences,
    resolvedTheme,
    focused,
    visible,
    onClose: () => void coordinator.userClose(windowId),
    readOnly: aggregate,
    sessions: view.mode === "start" ? serverSessions : sessions,
    tabSessions,
    targetSessionId,
    onAnnotationPanelChange: setAnnotationTab,
    onOpenSession,
    onOpenStart: () => openStatic("/browser"),
    onOpenJournal: (tabId, kind) => openStatic("/browser/journal", tabId, kind),
    onReveal: async () => {
      await coordinator.userFocus(windowId);
    },
    onOpenTab,
    onOpenSettings: () => {
      void coordinator.userOpen({
        app: "settings",
        route: { pathname: "/settings/browser", search },
      });
    },
    onOpenVault: () => {
      void coordinator.userOpen({
        app: "vault",
        route: { pathname: "/vault", search: { ...search, namespace: "browser" } },
      });
    },
    onCreateSession: () =>
      openForAgent("", {
        ...scope,
        workspaceId: workspaceId === "global" ? USER_SCOPE_SELECTOR : workspaceId,
        fixedComputer: true,
      }),
  } satisfies BrowserWindowOptions;
}

function useServerSessions(scope: BrowserScope, enabled: boolean) {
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

function useTabSessions(scope: BrowserScope, readOnly: boolean, tabId = "") {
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

function useBrowserSessions(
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
