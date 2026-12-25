import { getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { toast } from "@compozy/ui";

import { browserApi } from "../adapters/browser-api";
import type { BrowserTabUpdate } from "../adapters/browser-home-api";
import { copyBrowserAddress } from "../lib/browser-address";
import type { BrowserGroupAction, BrowserTabAction } from "../lib/browser-menus";
import {
  browserPageTab,
  type BrowserPageTab,
  type BrowserTabSection,
} from "../lib/browser-tab-groups";
import type { BrowserTab } from "../types";
import { useBrowserGroupCollapse } from "./use-browser-group-collapse";
import { useBrowserHomeTabs, useBrowserRecentlyClosed, useBrowserUnseen } from "./use-browser-home";
import { useBrowserTabCommands } from "./use-browser-tab-commands";
import { useBrowserTabs } from "./use-browser-tabs";
import type { BrowserWindowOptions } from "./use-browser-window";

const SESSION_GROUP = "agent:";

function reportFailure(error: Error) {
  if (error.name !== "AbortError") toast.error(error.message);
}

/** What the runtime can do to a tab now. The menu leaves out the rest. */
function tabActions(tab: BrowserTab, app: BrowserWindowOptions): ReadonlySet<BrowserTabAction> {
  const can = new Set<BrowserTabAction>([
    "copyAddress",
    "pin",
    "unpin",
    "mute",
    "unmute",
    "close",
    "closeOthers",
    "closeGroup",
  ]);
  const { owner, draining, annotating, devtools } = tab.control;
  const held = draining || annotating || devtools || tab.viewer?.can_drive === false;
  const awake = tab.state === undefined || tab.state === "ready";
  if (awake && !held && !owner.startsWith("agent:")) can.add("reload");
  // The address of a page that the vault filled can hold a secret, so it does not open again.
  if (tab.url && !tab.vault_tainted) can.add("duplicate");
  if (app.onOpenInSplit) can.add("openInSplit");
  if (app.onReopenLast) can.add("reopen");
  return can;
}

/** The pages of the Browser in one window, and what the strip and its menus do with them. */
export function useBrowserStrip(app: BrowserWindowOptions) {
  const locale = useLocale();
  const { computerId, profile, workspaceId, home = "", visible } = app;
  const scope = { computerId, profile, workspaceId };
  // The Start of All projects lists the pages of every project. Each one opens in its own.
  const aggregate = workspaceId === "global";
  const readOnly = Boolean(app.readOnly);
  const shown = visible !== false;

  const list = useBrowserHomeTabs(scope, home, { enabled: shown });
  const closed = useBrowserRecentlyClosed(scope, home, { enabled: shown && !readOnly });
  const unseen = useBrowserUnseen(scope);
  const { collapsed, toggle } = useBrowserGroupCollapse(scope, home);
  const commands = useBrowserTabCommands(scope);
  const { open } = useBrowserTabs(scope, false);

  const tabById = new Map(list.tabs.map(tab => [tab.tab_id, tab]));
  const tabs = list.tabs.map(tab =>
    browserPageTab(tab, { unseen: unseen.has(tab.tab_id), readOnly }, locale)
  );

  function show(tabId: string, owner?: string) {
    if (aggregate || !app.onSelectTab) app.onOpenTab(tabId, owner);
    else app.onSelectTab(tabId);
  }

  function select(id: string) {
    show(id, aggregate ? tabById.get(id)?.workspace_id : undefined);
  }

  function close(ids: readonly string[]) {
    const closing = ids.flatMap(id => tabById.get(id) ?? []);
    if (closing.length) app.onCloseTabs?.(closing);
  }

  function update(id: string, change: BrowserTabUpdate) {
    const tab = tabById.get(id);
    if (!tab) return;
    return commands.updateTab(tab, change).catch(() => {
      toast.error(m.browser_could_not_update_the_tab({}, { locale: getLocale() }));
    });
  }

  function reopen(id: string) {
    void commands.reopenTab(id).then(
      tab => show(tab.tab_id),
      () => toast.error(m.browser_could_not_reopen_the_tab({}, { locale: getLocale() }))
    );
  }

  function reload(tab: BrowserTab) {
    const owner = { ...scope, workspaceId: tab.workspace_id || workspaceId };
    browserApi
      .navigate(owner, tab.tab_id, {
        url: "",
        direction: "",
        // A slow page is usable before its load ends, so the wait must not end as a failure.
        readiness: "none",
        timeout_ms: 30_000,
        reload: true,
      })
      .catch(reportFailure);
  }

  function duplicate(tab: BrowserTab) {
    open.mutate(
      {
        ownerWorkspaceId: tab.workspace_id,
        url: tab.url,
        session_id: tab.home_session_id || undefined,
        browser_profile: tab.browser_profile,
        ephemeral: tab.browser_profile === "incognito",
        reuse_existing: false,
        reveal: true,
        runtime: tab.runtime,
        viewport: tab.viewport,
      },
      {
        onSuccess: result => {
          if ("tab_id" in result) show(result.tab_id, aggregate ? tab.workspace_id : undefined);
          else app.onOpenStart?.();
        },
        onError: reportFailure,
      }
    );
  }

  /** The tabs of a group that can close. A pinned tab closes only by itself. */
  function groupMembers(key: string) {
    return tabs.flatMap(tab =>
      tab.group.key === key && tab.canClose && !tab.pinned ? tab.id : []
    );
  }

  function tabMenu(page: BrowserPageTab) {
    const tab = tabById.get(page.id);
    if (!tab) return;
    const others = groupMembers(page.group.key).filter(id => id !== page.id);
    const run: Record<BrowserTabAction, () => void> = {
      reload: () => reload(tab),
      duplicate: () => duplicate(tab),
      copyAddress: () => void copyBrowserAddress(tab.url),
      openInSplit: () => app.onOpenInSplit?.(tab),
      pin: () => void update(page.id, { pinned: true }),
      unpin: () => void update(page.id, { pinned: false }),
      mute: () => void update(page.id, { muted: true }),
      unmute: () => void update(page.id, { muted: false }),
      close: () => close([page.id]),
      closeOthers: () => close(others),
      closeGroup: () => close(groupMembers(page.group.key)),
      reopen: () => app.onReopenLast?.(),
    };
    return {
      tab: page,
      can: tabActions(tab, app),
      hasOthers: others.length > 0,
      hasClosed: closed.length > 0,
      readOnly,
      shortcuts: app.shortcuts,
      onAction: (action: BrowserTabAction) => run[action](),
    };
  }

  function groupMenu({ key, tabs: members }: BrowserTabSection) {
    const sessionId = key.startsWith(SESSION_GROUP) ? key.slice(SESSION_GROUP.length) : "";
    const run: Record<BrowserGroupAction, () => void> = {
      openSession: () =>
        app.onOpenSession(sessionId, tabById.get(members[0]?.id ?? "")?.workspace_id),
      toggle: () => toggle(key),
      close: () => close(groupMembers(key)),
    };
    return {
      collapsed: collapsed.has(key),
      can: new Set<BrowserGroupAction>(
        sessionId ? ["openSession", "toggle", "close"] : ["toggle", "close"]
      ),
      readOnly,
      onAction: (action: BrowserGroupAction) => run[action](),
    };
  }

  return {
    tabs,
    closed: closed.map(tab => browserPageTab(tab, {}, locale)),
    collapsed,
    readOnly,
    tabMenu,
    groupMenu,
    select,
    close,
    reopen,
    toggleGroup: toggle,
    mute: (id: string, muted: boolean) => void update(id, { muted }),
    /** The list of every project has no order of its own to change. */
    move: aggregate
      ? undefined
      : (id: string, afterId: string) => update(id, { after_tab_id: afterId }),
  };
}
