import type { OperationRequestBody, OperationResponse } from "@/lib/api-contract";
import { isRemoteComputerId } from "@/lib/computer-scope";
import type { BrowserScope, BrowserTab, BrowserTabPage } from "../types";
import { BrowserApiError, json, segment } from "./browser-http";

export type BrowserTabUpdate = OperationRequestBody<"browserUpdate">;
export type BrowserCloseFailure = NonNullable<
  OperationResponse<"browserBulkClose", 200>["failed"]
>[number];
type CloseTarget = Pick<BrowserTab, "tab_id" | "life">;
/** Without `life`, the close applies to the tab as it is now. */
type CloseOneTarget = Pick<BrowserTab, "tab_id"> &
  Partial<CloseTarget> & { window_close?: boolean };

/** What a remote computer on an older release does not send. */
const LEGACY_TAB = {
  home_session_id: "",
  group: { key: "operator", label: "", color: 0, order: 0 },
  position: 0,
  pinned: false,
  audible: false,
  muted: false,
  use: {},
  life: 0,
} satisfies Partial<BrowserTab>;

export function readBrowserTab(tab: BrowserTab): BrowserTab {
  return { ...LEGACY_TAB, ...tab };
}

export function readBrowserTabPage(page: BrowserTabPage): BrowserTabPage {
  return { ...page, tabs: page.tabs?.map(readBrowserTab) ?? null };
}

const tabPath = (id: string) => "/browsers/" + segment(id);

/** The tab is gone, or it reopened after the operator saw it. Either way this close is settled. */
function closeSettled(code: string) {
  return code === "browser_tab_not_found";
}

/** A remote computer on an older release has no route that closes many tabs. */
function bulkCloseMissing(scope: BrowserScope, error: unknown) {
  return (
    isRemoteComputerId(scope.computerId) &&
    error instanceof BrowserApiError &&
    [404, 405, 501].includes(error.status) &&
    (error.code === "browser_failed" || error.code === "route_not_remote")
  );
}

/** A window gets the retained page, null for a close by another client, or undefined for its own close. */
async function closeTab(
  scope: BrowserScope,
  tab: CloseOneTarget,
  signal?: AbortSignal
): Promise<BrowserTab | null | undefined> {
  try {
    const result = await json<OperationResponse<"browserClose", 200>>(scope, tabPath(tab.tab_id), {
      method: "DELETE",
      params: { life: tab.life, window_close: tab.window_close },
      signal,
    });
    // Only a window must also account for a page that reopened during the close.
    if (!result.closed && result.tab && (tab.window_close || result.tab.life === tab.life))
      return readBrowserTab(result.tab);
    if (tab.window_close && !result.closed) return null;
  } catch (error) {
    if (!(error instanceof BrowserApiError) || !closeSettled(error.code)) throw error;
    if (tab.window_close) return null;
  }
}

async function closeEach(scope: BrowserScope, tabs: readonly CloseTarget[], signal?: AbortSignal) {
  const settled = await Promise.allSettled(tabs.map(tab => closeTab(scope, tab, signal)));
  return settled.flatMap((result, index): BrowserCloseFailure[] => {
    const tab = tabs[index];
    if (result.status === "fulfilled" || !tab) return [];
    const { reason } = result;
    return [
      {
        tab_id: tab.tab_id,
        code: reason instanceof BrowserApiError ? reason.code : "browser_failed",
        message: reason instanceof Error ? reason.message : "",
      },
    ];
  });
}

export const browserHomeApi = {
  closeTab,
  /** Pending sign-ins that a session and its subagents asked for, on any page. */
  pendingLogins(scope: BrowserScope, sessionId: string, signal?: AbortSignal) {
    return json<OperationResponse<"browserLoginList", 200>>(scope, "/browser-login-requests", {
      params: { session_id: sessionId },
      signal,
    });
  },
  /** Closes tabs of one workspace and returns those that stayed open. */
  async closeTabs(
    scope: BrowserScope,
    tabs: readonly CloseTarget[],
    signal?: AbortSignal
  ): Promise<BrowserCloseFailure[]> {
    const body: OperationRequestBody<"browserBulkClose"> = {
      tabs: tabs.map(({ tab_id, life }) => ({ tab_id, life })),
    };
    try {
      const result = await json<OperationResponse<"browserBulkClose", 200>>(
        scope,
        "/browser-close",
        { method: "POST", body, signal }
      );
      return (result.failed ?? []).filter(failure => !closeSettled(failure.code));
    } catch (error) {
      if (!bulkCloseMissing(scope, error)) throw error;
      return closeEach(scope, tabs, signal);
    }
  },
  async reopenTab(scope: BrowserScope, target: string | CloseTarget, signal?: AbortSignal) {
    const tabId = typeof target === "string" ? target : target.tab_id;
    const life = typeof target === "string" ? undefined : target.life;
    const path = tabPath(tabId) + "/reopen";
    return readBrowserTab(
      await json<BrowserTab>(scope, path, {
        method: "POST",
        params: { life },
        signal,
      })
    );
  },
  /** Returns the newest closed tab of one Browser, or null when it has none to return. */
  async reopenLast(scope: BrowserScope, sessionId: string, signal?: AbortSignal) {
    const body: OperationRequestBody<"browserReopenLatest"> = { session_id: sessionId };
    try {
      return readBrowserTab(
        await json<BrowserTab>(scope, "/browser-reopen", { method: "POST", body, signal })
      );
    } catch (error) {
      if (
        error instanceof BrowserApiError &&
        (error.code === "browser_tab_not_reopenable" || error.code === "browser_tab_not_found")
      )
        return null;
      throw error;
    }
  },
  async updateTab(
    scope: BrowserScope,
    tabId: string,
    update: BrowserTabUpdate,
    signal?: AbortSignal
  ) {
    const path = tabPath(tabId);
    return readBrowserTab(
      await json<BrowserTab>(scope, path, { method: "PATCH", body: update, signal })
    );
  },
};
