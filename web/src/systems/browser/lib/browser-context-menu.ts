import type { BrowserPageAction, BrowserPageTarget } from "./browser-menus";
import type { BrowserPoint } from "./browser-wire-client";
import type { BrowserContextAction, BrowserWireEvent } from "./browser-wire-messages";

export type BrowserContextMenuEvent = Extract<BrowserWireEvent, { type: "context_menu" }>;

/** A desktop page gives the point in this window too, because the app scales the page itself. */
export type BrowserPageMenuEvent = BrowserContextMenuEvent & { client?: BrowserPoint };

/** The rows that the daemon does. This client does the others. */
export const contextActions: Partial<Record<BrowserPageAction, BrowserContextAction>> = {
  paste: "paste",
  selectAll: "select_all",
  copyImage: "copy_image",
  saveImage: "save_image",
  inspect: "inspect",
};

export function contextMenuTarget(event: BrowserContextMenuEvent): BrowserPageTarget {
  const { target, url = "", link_url: link, text = "", selected } = event;
  switch (target) {
    case "link":
      return { kind: target, url };
    case "image":
      return { kind: target, url, link };
    case "selection":
      return { kind: target, text, link };
    case "field":
      return { kind: target, selected };
    default:
      return { kind: "page" };
  }
}

/** The actions of one menu: those of this client, and those that the daemon named. */
export function contextMenuActions(
  event: BrowserContextMenuEvent,
  client: { copy: boolean; addToConversation: boolean }
): ReadonlySet<BrowserPageAction> {
  const can = new Set<BrowserPageAction>([
    "back",
    "forward",
    "reload",
    "openLink",
    "copyLink",
    "search",
  ]);
  if (client.copy) can.add("copy");
  if (client.addToConversation) can.add("addToConversation");
  const offered = new Set(event.actions);
  for (const [action, wire] of Object.entries(contextActions)) {
    if (offered.has(wire)) can.add(action as BrowserPageAction);
  }
  return can;
}
