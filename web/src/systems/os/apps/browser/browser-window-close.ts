import { toast } from "@compozy/ui";
import type { QueryClient } from "@tanstack/react-query";
import type { BrowserScope, BrowserTab } from "@/systems/browser";
import {
  focusedWorkspaceSelector,
  windowDataScope,
  WINDOW_BINDING_SEARCH_KEY,
} from "@/systems/workspace";
import { matchBrowserInstance } from "../../lib/app-catalog";
import { sessionWindowRouteComputer } from "../../lib/session-window-identity";
import type { WindowCloseGuard } from "../../lib/window-close-targets";
import type { OsWindow } from "../../lib/os-types";

interface CloseContext {
  workspaceId: string | null;
  profile: string;
  readOnly: boolean;
  client: QueryClient;
  windows: () => readonly OsWindow[];
  active: () => boolean;
}
interface Page {
  scope: BrowserScope;
  id: string;
  key: string;
}
function browserPage(window: OsWindow, context: CloseContext): Page | undefined {
  if (window.app !== "browser") return;
  const id = matchBrowserInstance(window.route.pathname);
  if (!id) return;
  const workspaceId = focusedWorkspaceSelector(
    windowDataScope(context.workspaceId, window.route.search[WINDOW_BINDING_SEARCH_KEY])
  );
  if (!workspaceId) return;
  const computerId = sessionWindowRouteComputer(window.route);
  return {
    scope: { workspaceId, computerId, profile: context.profile },
    id,
    key: JSON.stringify([workspaceId, computerId, id]),
  };
}

function keepOpenReason(tab: BrowserTab) {
  if (tab.state === "dormant") return "This background tab is dormant.";
  if (tab.control.login_req_id) return "A sign-in is pending.";
  if (tab.control.owner.startsWith("agent:")) return "An agent is driving this tab.";
  if (tab.origin?.background) return "This tab is running in the background.";
  if (!tab.viewer?.driving && tab.control.owner !== "unclaimed")
    return "Another person is driving this tab.";
}

function closeFailure(error: unknown) {
  toast.error("Could not close the browser tab", {
    description: error instanceof Error ? error.message : "Try again.",
  });
}

async function closePage(
  context: CloseContext,
  page: Page,
  current: () => boolean,
  override = false
): Promise<boolean> {
  const { browserApi, browserKeys, browserQueries, BrowserApiError } =
    await import("@/systems/browser");
  const { scope, id } = page;
  const refresh = () => {
    void context.client.invalidateQueries({ queryKey: browserKeys.tabs(scope) });
    void context.client.invalidateQueries({ queryKey: browserKeys.tab(scope, id) });
  };
  if (!current()) return false;
  try {
    // A GET would reopen a dormant page just to close its window.
    const cached = context.client.getQueryState(browserQueries.tab(scope, id).queryKey);
    const list = context.client.getQueryState(browserQueries.tabs(scope).queryKey);
    const saved =
      list && list.dataUpdatedAt > (cached?.dataUpdatedAt ?? 0)
        ? list.data?.pages.flatMap(page => page.tabs ?? []).find(tab => tab.tab_id === id)
        : cached?.data;
    const tab =
      saved?.state === "dormant"
        ? saved
        : await browserApi.get(scope, id, AbortSignal.timeout(15000));
    if (!current()) return false;
    if (!tab.viewer?.can_close || tab.state === "closing") return true;
    if (tab.state === "switching" || tab.state === "attaching")
      throw new Error("The tab is not ready. Try again when it finishes moving.");
    const reason = keepOpenReason(tab);
    if (reason && !override) {
      const stillHidden = () =>
        context.active() &&
        !context.windows().some(win => browserPage(win, context)?.key === page.key);
      toast.info("Tab kept open", {
        description: [tab.title, reason].filter(Boolean).join(" · "),
        action: {
          label: "Close anyway",
          onClick: () => {
            if (!stillHidden()) return;
            void closePage(context, page, stillHidden, true).catch(closeFailure);
          },
        },
      });
      return true;
    }
    const result = await browserApi.close(scope, id, AbortSignal.timeout(15000));
    if (!result.closed || result.tab_id !== id)
      throw new Error("The browser did not confirm closure. Try again.");
    refresh();
    return true;
  } catch (error) {
    refresh();
    if (error instanceof BrowserApiError && error.code === "browser_tab_not_found") return true;
    throw error;
  }
}

/** Only an explicit window command can close the last view of a page. */
export function browserCloseGuard(context: CloseContext): WindowCloseGuard {
  return async (targets, isCurrent) => {
    if (context.readOnly) return true;
    const removing = new Set(targets.map(win => win.id));
    const pages = new Map<string, Page>();
    for (const target of targets) {
      const page = browserPage(target, context);
      if (page) pages.set(page.key, page);
    }
    try {
      for (const page of pages.values()) {
        if (!isCurrent()) return false;
        const lastView = () =>
          !context
            .windows()
            .some(win => !removing.has(win.id) && browserPage(win, context)?.key === page.key);
        if (!lastView()) continue;
        if (!(await closePage(context, page, () => isCurrent() && lastView()))) return false;
      }
      return true;
    } catch (error) {
      closeFailure(error);
      return false;
    }
  };
}
