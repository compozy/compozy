import type {
  BrowserGroupAction,
  BrowserPageAction,
  BrowserPageTarget,
  BrowserTabAction,
} from "../lib/browser-menus";

/** All page actions of a page in the desktop app. */
export const desktopPageActions: ReadonlySet<BrowserPageAction> = new Set([
  "back",
  "forward",
  "reload",
  "copy",
  "paste",
  "selectAll",
  "openLink",
  "copyLink",
  "copyImage",
  "saveImage",
  "search",
  "addToConversation",
  "inspect",
]);

/** A streamed page has no DevTools and does not give the pixels of an image. */
export const streamedPageActions: ReadonlySet<BrowserPageAction> = new Set(
  [...desktopPageActions].filter(action => !["copyImage", "saveImage", "inspect"].includes(action))
);

export const allTabActions: ReadonlySet<BrowserTabAction> = new Set([
  "reload",
  "duplicate",
  "copyAddress",
  "openInSplit",
  "pin",
  "unpin",
  "mute",
  "unmute",
  "close",
  "closeOthers",
  "closeGroup",
  "reopen",
]);
export const allGroupActions: ReadonlySet<BrowserGroupAction> = new Set([
  "openSession",
  "toggle",
  "close",
]);

export const menuTargets: Record<BrowserPageTarget["kind"], BrowserPageTarget> = {
  page: { kind: "page" },
  link: { kind: "link", url: "https://www.w3.org/WAI/WCAG22/Understanding/contrast-enhanced" },
  image: { kind: "image", url: "https://staging.northstar.example/hero.webp" },
  selection: { kind: "selection", text: "a contrast ratio of at least 4.5:1" },
  field: { kind: "field" },
};
