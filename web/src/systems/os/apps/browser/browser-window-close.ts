import { toast, type ToastId } from "@compozy/ui";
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
  closeViewOnly: (windowId: string) => Promise<boolean>;
}
interface Page {
  scope: BrowserScope;
  id: string;
  key: string;
  windowId: string;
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
    windowId: window.id,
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

function offerViewClose(context: CloseContext, page: Page, current: () => boolean) {
  toast.error("Could not close the browser tab", {
    description: "The page may still be open. Retry or close only this window.",
    action: {
      label: "Close window only",
      onClick: () => {
        if (!context.active() || !current()) return;
        void context
          .closeViewOnly(page.windowId)
          .then(closed => {
            if (!closed) toast.error("Could not close the window. Try again.");
          })
          .catch(closeFailure);
      },
    },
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
    // A transition temporarily clears all viewer permissions, including can_close.
    if (tab.state === "switching" || tab.state === "attaching") {
      refresh();
      closeFailure(new Error("The tab is not ready. Try again when it finishes moving."));
      return false;
    }
    if (!tab.viewer?.can_close || tab.state === "closing") return true;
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
    try {
      const result = await browserApi.close(scope, id, AbortSignal.timeout(15000));
      if (!result.closed || result.tab_id !== id)
        throw new Error("The browser did not confirm closure. Try again.");
    } catch (error) {
      if (!(error instanceof BrowserApiError) || error.status !== 404 || tab.state === "dormant")
        throw error;
      // A runtime switch can make DELETE miss a live tab after the preflight.
      if (!current()) return false;
      await browserApi.get(scope, id, AbortSignal.timeout(15000));
      if (!current()) return false;
      refresh();
      closeFailure(new Error("The tab is still open. Try again."));
      return false;
    }
    refresh();
    return true;
  } catch (error) {
    if (!current()) return false;
    const status = error instanceof BrowserApiError ? error.status : undefined;
    if (status === 403 || status === 404) {
      void context.client.invalidateQueries({ queryKey: browserKeys.tabs(scope) });
      return true;
    }
    if (status === 409 || override) {
      refresh();
      throw error;
    }
    offerViewClose(context, page, current);
    return false;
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
    if (!pages.size) return true;
    const pending = pages.values();
    async function next(): Promise<boolean> {
      if (!isCurrent()) return false;
      const { done, value: page } = pending.next();
      if (done) return true;
      const lastView = () =>
        !context
          .windows()
          .some(win => !removing.has(win.id) && browserPage(win, context)?.key === page.key);
      if (lastView()) {
        try {
          if (!(await closePage(context, page, () => isCurrent() && lastView()))) return false;
        } catch (error) {
          closeFailure(error);
          return false;
        }
      }
      return next();
    }

    let progress: ToastId | undefined;
    const delay = setTimeout(() => {
      progress = toast.message(
        pages.size === 1 ? "Closing browser tab…" : "Closing browser tabs…",
        {
          duration: Infinity,
          dismissible: false,
        }
      );
    }, 250);
    try {
      const results = await Promise.all(Array.from({ length: Math.min(pages.size, 4) }, next));
      return results.every(Boolean);
    } finally {
      clearTimeout(delay);
      if (progress !== undefined) toast.dismiss(progress);
    }
  };
}
