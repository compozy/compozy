import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { toast } from "@compozy/ui";
import { useState } from "react";
import { copyBrowserAddress, searchAddress } from "../lib/browser-address";
import {
  contextActions,
  contextMenuActions,
  contextMenuTarget,
  type BrowserContextMenuEvent,
} from "../lib/browser-context-menu";
import { targetLink, type BrowserPageAction, type BrowserPageTarget } from "../lib/browser-menus";
import type { BrowserTab, BrowserWindowAppProps } from "../types";
import type { useBrowserOpenPage } from "./use-browser-open-page";
import type { BrowserPassiveActions } from "./use-browser-passive-actions";

interface PageMenuOptions {
  passive: BrowserPassiveActions;
  openPage: ReturnType<typeof useBrowserOpenPage>["openPage"];
  history: { back?: () => void; forward?: () => void; reload: () => void };
}

/** The menu that the page asked for, until the page changes. */
export function useBrowserPageMenu(
  app: BrowserWindowAppProps,
  tab: BrowserTab,
  { passive, openPage, history }: PageMenuOptions
) {
  const [menu, setMenu] = useState<{ page: string; event: BrowserContextMenuEvent }>();
  const event = menu?.page === tab.url && !app.readOnly && !tab.vault_tainted && menu.event;
  const addSelection = app.addSelection?.(tab);

  async function daemonAction(id: string, action: BrowserPageAction) {
    const wire = contextActions[action];
    if (!wire) return;
    let text: string | undefined;
    if (wire === "paste") {
      try {
        text = await navigator.clipboard.readText();
      } catch {
        toast.error(
          m.browser_your_browser_refused_access_to_the_clipboard({}, { locale: getLocale() })
        );
        return;
      }
      if (!text) return;
    }
    passive.stream?.send({ type: "context_action", menu_id: id, action: wire, text });
  }
  function run(id: string, action: BrowserPageAction, target: BrowserPageTarget) {
    const link = targetLink(target);
    switch (action) {
      case "back":
        return history.back?.();
      case "forward":
        return history.forward?.();
      case "reload":
        return history.reload();
      case "copy":
        return void passive.copy();
      case "openLink":
        if (link) openPage(link, { background: true });
        return;
      case "copyLink":
        if (link) void copyBrowserAddress(link);
        return;
      case "search": {
        const url = target.kind === "selection" && searchAddress(target.text, app.searchUrl);
        if (url) openPage(url);
        return;
      }
      case "addToConversation":
        if (target.kind === "selection") addSelection?.(target.text);
        return;
      default:
        void daemonAction(id, action);
    }
  }
  return {
    receive: (next: BrowserContextMenuEvent) => setMenu({ page: tab.url, event: next }),
    close: () => setMenu(undefined),
    open: event
      ? {
          id: event.menu_id,
          point: { x: event.x, y: event.y },
          target: contextMenuTarget(event),
          can: contextMenuActions(event, {
            copy: passive.supported,
            addToConversation: Boolean(addSelection),
          }),
          history: { back: Boolean(history.back), forward: Boolean(history.forward) },
          onAction: (action: BrowserPageAction, target: BrowserPageTarget) =>
            run(event.menu_id, action, target),
        }
      : undefined,
  };
}
