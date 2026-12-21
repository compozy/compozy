import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_apps";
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
  if (!workspaceId && context.workspaceId !== "global") return;
  const computerId = sessionWindowRouteComputer(window.route);
  return {
    scope: { workspaceId: workspaceId || "global", computerId, profile: context.profile },
    id,
    windowId: window.id,
    key: JSON.stringify([context.profile, computerId, id]),
  };
}

function keepOpenReason(tab: BrowserTab, locale: Locale = getLocale()) {
  if (tab.state === "dormant") return m.shell_apps_this_background_tab_is_dormant({}, { locale });
  if (tab.control.login_req_id) return m.shell_apps_a_sign_in_is_pending({}, { locale });
  if (tab.control.owner.startsWith("agent:"))
    return m.shell_apps_an_agent_is_driving_this_tab({}, { locale });
  if (tab.origin?.background)
    return m.shell_apps_this_tab_is_running_in_the_background({}, { locale });
  if (!tab.viewer?.driving && tab.control.owner !== "unclaimed")
    return m.shell_apps_another_person_is_driving_this_tab({}, { locale });
}

function closeFailure(error: unknown) {
  const locale = getLocale();
  toast.error(m.shell_apps_could_not_close_the_browser_tab({}, { locale }), {
    description:
      error instanceof Error ? error.message : m.shell_apps_try_again_label({}, { locale }),
  });
}

function offerViewClose(
  context: CloseContext,
  page: Page,
  current: () => boolean,
  locale: Locale = getLocale()
) {
  toast.error(m.shell_apps_could_not_close_the_browser_tab({}, { locale }), {
    description: m.shell_apps_the_page_may_still_be_open_retry_or({}, { locale }),
    action: {
      label: m.shell_apps_close_window_only({}, { locale }),
      onClick: () => {
        if (!context.active() || !current()) return;
        void context
          .closeViewOnly(page.windowId)
          .then(closed => {
            if (!closed)
              toast.error(m.shell_apps_could_not_close_the_window_try_again({}, { locale }));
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
  const { id } = page;
  let scope = page.scope;
  let listed: BrowserTab | undefined;
  const refresh = () => {
    void context.client.invalidateQueries({
      queryKey: browserKeys.tabs({ ...scope, workspaceId: "global" }),
    });
    void context.client.invalidateQueries({ queryKey: browserKeys.tabs(scope) });
    void context.client.invalidateQueries({ queryKey: browserKeys.tab(scope, id) });
  };
  if (!current()) return false;
  try {
    if (scope.workspaceId === "global") {
      const signal = AbortSignal.timeout(15000);
      let cursor = "";
      do {
        const result = await browserApi.list(scope, { cursor, limit: 100 }, signal);
        listed = result.tabs?.find(tab => tab.tab_id === id);
        const owner = listed?.workspace_id;
        if (owner) {
          scope = { ...scope, workspaceId: owner };
          break;
        }
        cursor = result.next_cursor ?? "";
      } while (cursor && current());
      if (scope.workspaceId === "global") return true;
    }
    if (!current()) return false;
    // A GET would reopen a dormant page just to close its window.
    const cached = context.client.getQueryState(browserQueries.tab(scope, id).queryKey);
    const list = context.client.getQueryState(browserQueries.tabs(scope).queryKey);
    const saved =
      listed ??
      (list && list.dataUpdatedAt > (cached?.dataUpdatedAt ?? 0)
        ? list.data?.pages.flatMap(page => page.tabs ?? []).find(tab => tab.tab_id === id)
        : cached?.data);
    const tab =
      saved?.state === "dormant"
        ? saved
        : await browserApi.get(scope, id, AbortSignal.timeout(15000));
    if (!current()) return false;
    // A transition temporarily clears all viewer permissions, including can_close.
    if (tab.state === "switching" || tab.state === "attaching") {
      refresh();
      closeFailure(
        new Error(m.shell_apps_the_tab_is_not_ready_try_again_when({}, { locale: getLocale() }))
      );
      return false;
    }
    if (!tab.viewer?.can_close || tab.state === "closing") return true;
    const reason = keepOpenReason(tab, getLocale());
    if (reason && !override) {
      const stillHidden = () =>
        context.active() &&
        !context.windows().some(win => browserPage(win, context)?.key === page.key);
      toast.info(m.shell_apps_tab_kept_open({}, { locale: getLocale() }), {
        description: [tab.title, reason].filter(Boolean).join(" · "),
        action: {
          label: m.shell_apps_close_anyway({}, { locale: getLocale() }),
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
        throw new Error(
          m.shell_apps_the_browser_did_not_confirm_closure_try_again({}, { locale: getLocale() })
        );
    } catch (error) {
      if (!(error instanceof BrowserApiError) || error.status !== 404 || tab.state === "dormant")
        throw error;
      // A runtime switch can make DELETE miss a live tab after the preflight.
      if (!current()) return false;
      await browserApi.get(scope, id, AbortSignal.timeout(15000));
      if (!current()) return false;
      refresh();
      closeFailure(
        new Error(m.shell_apps_the_tab_is_still_open_try_again({}, { locale: getLocale() }))
      );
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
    offerViewClose(context, page, current, getLocale());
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
      const locale = getLocale();
      progress = toast.message(
        pages.size === 1
          ? m.shell_apps_closing_browser_tab({}, { locale })
          : m.shell_apps_closing_browser_tabs({}, { locale }),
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
