import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { shallowEqual } from "@xstate/store";
import { useSelector } from "@xstate/store-react";
import { useState } from "react";

import { isRemoteComputerId } from "@/lib/computer-scope";
import type { BrowserShell, BrowserWindowOptions } from "@/systems/browser";
import { useProfileReadScope } from "@/systems/profiles";
import { useSessionCreateActions } from "@/systems/session";
import { useThemePreference } from "@/systems/theme";
import {
  focusedWorkspaceSelector,
  useActiveWorkspace,
  useWindowBindingSearch,
  useWindowDataWorkspace,
  USER_SCOPE_SELECTOR,
} from "@/systems/workspace";

import { useDesktop } from "../../../hooks/use-desktop";
import { useOsShell } from "../../../hooks/use-os-shell";
import { matchBrowserInstance } from "../../../lib/app-catalog";
import {
  BROWSER_JOURNAL_PATH,
  BROWSER_START_PATH,
  browserRouteSession,
} from "../../../lib/browser-window-identity";
import type { OsWindowRoute } from "../../../lib/os-types";
import { sessionWindowRouteComputer } from "../../../lib/session-window-identity";
import { shortcutActionLabel } from "../../../lib/window-manager-shortcuts";
import { browserWindowsStore, localBrowserSelection } from "../../../stores/browser-windows-store";
import { useBrowserConversationActions } from "./use-browser-conversation-actions";
import { useBrowserWindowPreferences } from "./use-browser-window-preferences";
import {
  useBrowserSessions,
  useHomeSessionTitle,
  useServerSessions,
  useTabSessions,
} from "./use-browser-window-sessions";
import { useBrowserWindowKeys } from "./use-browser-window-keys";
import { useBrowserWindowTabs } from "./use-browser-window-tabs";

const START_ROUTE: OsWindowRoute = { pathname: BROWSER_START_PATH, search: {} };

function browserWindowMode(
  { pathname, search }: OsWindowRoute,
  selected: string | undefined
): Pick<BrowserWindowOptions, "mode" | "tabId" | "journalKind"> {
  const tabId = selected ?? matchBrowserInstance(pathname);
  if (tabId) return { mode: "tab", tabId };
  if (pathname !== BROWSER_JOURNAL_PATH) return { mode: "start" };
  return {
    mode: "journal",
    tabId: typeof search.tabId === "string" ? search.tabId : undefined,
    journalKind: typeof search.journalKind === "string" ? search.journalKind : undefined,
  };
}

function useBrowserWindowScope(windowId: string) {
  const route = useDesktop(state => state.windows[windowId]?.route) ?? START_ROUTE;
  const computerId = sessionWindowRouteComputer(route);
  const selected = useSelector(browserWindowsStore, state =>
    localBrowserSelection(state.context.selections, windowId, route)
  );
  const view = browserWindowMode(route, selected);
  const windowScope = useWindowDataWorkspace();
  const { dataScope, pending, workspaces } = useActiveWorkspace();
  const global = dataScope?.kind === "all" || windowScope?.kind === "all";
  const workspace = windowScope?.kind === "all" ? null : windowScope;
  const workspaceId =
    windowScope?.kind === "all" && view.mode !== "tab"
      ? "global"
      : focusedWorkspaceSelector(workspace);
  const binding = useWindowBindingSearch();
  const search = {
    ...binding,
    ...(isRemoteComputerId(computerId) ? { computer: computerId } : {}),
  };
  const { destination: profile, aggregate } = useProfileReadScope();
  return {
    scope: { workspaceId, computerId, profile },
    route,
    view,
    search,
    pending,
    workspace,
    aggregate,
    projectNames: global
      ? Object.fromEntries((workspaces ?? []).map(project => [project.id, project.name]))
      : undefined,
  };
}

/** The keys that open, close and return a tab. */
function useTabShortcutLabels() {
  return useDesktop(state => {
    const effective = state.windowManagerConfig?.effectiveShortcuts;
    return {
      newTab: shortcutActionLabel(effective, "window.tab.new", navigator.platform) ?? undefined,
      close: shortcutActionLabel(effective, "window.close", navigator.platform) ?? undefined,
      reopen: shortcutActionLabel(effective, "window.tab.reopen", navigator.platform) ?? undefined,
    };
  }, shallowEqual);
}

export function useBrowserWindowController(windowId: string) {
  const locale = useLocale();
  const { coordinator } = useOsShell();
  const windowScope = useBrowserWindowScope(windowId);
  const { scope, route, view, search, pending, workspace, aggregate, projectNames } = windowScope;
  const { workspaceId, computerId, profile } = scope;
  const { openForAgent } = useSessionCreateActions();
  const { resolvedTheme } = useThemePreference();
  const preferences = useBrowserWindowPreferences(computerId, Boolean(workspaceId) && !aggregate);
  const focused = useDesktop(state => state.focusedId === windowId);
  const visible = useDesktop(state => {
    const window = state.windows[windowId];
    return window !== undefined && window.shown && window.desktopId === state.activeDesktopId;
  });
  const activeTabId = view.mode === "tab" ? view.tabId : undefined;
  const { startRequests, stepPage, ...tabs } = useBrowserWindowTabs({
    windowId,
    route,
    scope,
    activeTabId,
    visible,
    readOnly: aggregate,
  });
  const match = useBrowserWindowKeys({ active: focused && visible, onStep: stepPage });
  const shortcuts = useTabShortcutLabels();
  const sessionTitle = useHomeSessionTitle(scope, browserRouteSession(route));
  const [annotationTab, setAnnotationTab] = useState<string>();
  const serverSessions = useServerSessions(scope, view.mode === "start" && !aggregate);
  // Even in All profiles, the tab GET uses the window's concrete destination profile.
  const tabSessions = useTabSessions(scope, aggregate, activeTabId);
  const { sessions, targetSessionId, onOpenSession } = useBrowserSessions(
    workspace,
    profile,
    computerId,
    !aggregate && Boolean(activeTabId) && annotationTab === activeTabId
  );
  const conversationActions = useBrowserConversationActions(windowId, scope, aggregate);
  return {
    ...scope,
    ...view,
    ...tabs,
    shell: { match, startRequests },
    ...conversationActions,
    activeTabId,
    shortcuts,
    windowTitle: sessionTitle
      ? m.shell_apps_browser_of_session({ name: sessionTitle }, { locale })
      : undefined,
    projectNames,
    loadingScope: pending,
    ...preferences,
    resolvedTheme,
    focused,
    visible,
    readOnly: aggregate,
    sessions: view.mode === "start" ? serverSessions : sessions,
    tabSessions,
    targetSessionId,
    onAnnotationPanelChange: setAnnotationTab,
    onOpenSession,
    onOpenJournal: (tabId, kind) =>
      void coordinator.userOpen({
        app: "browser",
        navigateMode: "replace",
        route: {
          pathname: BROWSER_JOURNAL_PATH,
          search: { ...search, ...(tabId && { tabId }), ...(kind && { journalKind: kind }) },
        },
      }),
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
  } satisfies BrowserWindowOptions & { shell: BrowserShell };
}
