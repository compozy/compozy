import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { tidyMenuTree, type MenuTreeNode } from "@compozy/ui";
import { browserLocation, searchEngineName } from "./browser-address";
import type { BrowserShortcutAction, BrowserShortcutLabels } from "./browser-shortcut-labels";

/** What the operator right-clicked in a page. */
export type BrowserPageTarget =
  | { kind: "page" }
  | { kind: "link"; url: string }
  /** `link` is the address of the link around the image or the selection. */
  | { kind: "image"; url: string; link?: string }
  /** `text` is empty when the runtime does not report it, for example because it is too long. */
  | { kind: "selection"; text: string; link?: string }
  /** `selected` is true when some of the field's text is selected. */
  | { kind: "field"; selected?: boolean };

export type BrowserPageAction =
  | "back"
  | "forward"
  | "reload"
  | "copy"
  | "paste"
  | "selectAll"
  | "openLink"
  | "copyLink"
  | "copyImage"
  | "saveImage"
  | "search"
  | "addToConversation"
  | "inspect";

export interface BrowserPageMenuOptions {
  target: BrowserPageTarget;
  /** The actions that the runtime can do. The menu leaves out the others. */
  can: ReadonlySet<BrowserPageAction>;
  history?: { back?: boolean; forward?: boolean };
  /** The operator cannot change the page, because an agent has control. */
  locked?: boolean;
  shortcuts?: BrowserShortcutLabels;
  searchUrl?: string;
  onAction: (action: BrowserPageAction, target: BrowserPageTarget) => void;
}

const separator = (id: string): MenuTreeNode => ({ kind: "separator", id });

const pageMenus: Record<BrowserPageTarget["kind"], readonly (readonly BrowserPageAction[])[]> = {
  page: [["back", "forward", "reload"], ["copy", "paste", "selectAll"], ["inspect"]],
  link: [["openLink", "copyLink"], ["inspect"]],
  image: [["openLink", "copyLink"], ["copyImage", "saveImage"], ["inspect"]],
  selection: [["openLink", "copyLink"], ["copy", "search", "addToConversation"], ["inspect"]],
  field: [["copy", "paste", "selectAll"], ["inspect"]],
};

/** These actions change nothing in the page, so an agent's control does not stop them. */
const readActions = new Set<BrowserPageAction>([
  "copy",
  "openLink",
  "copyLink",
  "copyImage",
  "saveImage",
  "search",
  "addToConversation",
]);

const pageLabels = {
  back: m.browser_back,
  forward: m.browser_forward,
  reload: m.browser_reload,
  copy: m.browser_copy,
  paste: m.browser_paste,
  selectAll: m.browser_select_all,
  openLink: m.browser_open_in_new_tab,
  copyLink: m.browser_copy_link_address,
  copyImage: m.browser_copy_image,
  saveImage: m.browser_save_image,
  addToConversation: m.browser_add_to_conversation,
  inspect: m.browser_inspect,
};

const pageShortcuts: Partial<Record<BrowserPageAction, BrowserShortcutAction>> = {
  back: "back",
  forward: "forward",
  reload: "reload",
  copy: "copy",
  paste: "paste",
  selectAll: "selectAll",
};

/** The link that the operator right-clicked, also when it holds an image or selected text. */
export function targetLink(target: BrowserPageTarget) {
  if (target.kind === "link") return target.url;
  return target.kind === "image" || target.kind === "selection" ? target.link : undefined;
}

function pageActionDisabled(
  action: BrowserPageAction,
  { target, history, locked }: BrowserPageMenuOptions
) {
  if (locked && !readActions.has(action)) return true;
  if (action === "back" || action === "forward") return !history?.[action];
  // The page has no selection and no field.
  if (target.kind === "page") return action === "copy" || action === "paste";
  return action === "copy" && target.kind === "field" && !target.selected;
}

/** The menu of a page, or of the element under the pointer. */
export function browserPageMenu(
  options: BrowserPageMenuOptions,
  locale: Locale = getLocale()
): MenuTreeNode[] {
  const { target, can, shortcuts = {}, searchUrl, onAction } = options;
  const link = targetLink(target);
  const supported = (action: BrowserPageAction) => {
    if (!can.has(action)) return false;
    // A script or mail link has no page to open.
    if (action === "openLink") return Boolean(link && browserLocation(link).href);
    // These two use the text. Copy uses the selection in the page.
    if (action === "search" || action === "addToConversation")
      return target.kind === "selection" && target.text !== "";
    return action !== "copyLink" || Boolean(link);
  };
  const nodes = pageMenus[target.kind].flatMap((actions, index): MenuTreeNode[] => [
    separator("group-" + index),
    ...actions.flatMap((action): MenuTreeNode[] => {
      if (!supported(action)) return [];
      const key = pageShortcuts[action];
      return [
        {
          kind: "item",
          id: action,
          label:
            action === "search"
              ? m.browser_search_engine_name({ engine: searchEngineName(searchUrl) }, { locale })
              : pageLabels[action]({}, { locale }),
          hint: key && shortcuts[key],
          disabled: pageActionDisabled(action, options),
          onSelect: () => onAction(action, target),
        },
      ];
    }),
  ]);
  return tidyMenuTree(nodes);
}

export type BrowserTabAction =
  | "reload"
  | "duplicate"
  | "copyAddress"
  | "openInSplit"
  | "pin"
  | "unpin"
  | "mute"
  | "unmute"
  | "close"
  | "closeOthers"
  | "closeGroup"
  | "reopen";

export interface BrowserTabMenuOptions {
  tab: {
    pinned: boolean;
    sound?: "playing" | "muted";
    group: { key: string };
    /** False while something that the operator cannot stop uses the tab. */
    canClose?: boolean;
  };
  /** The actions that this host can do. The menu leaves out the others. */
  can: ReadonlySet<BrowserTabAction>;
  /** Other tabs of the same group that can close. */
  hasOthers?: boolean;
  hasClosed?: boolean;
  readOnly?: boolean;
  shortcuts?: BrowserShortcutLabels;
  onAction: (action: BrowserTabAction) => void;
}

const tabLabels: Record<BrowserTabAction, typeof m.browser_reload> = {
  reload: m.browser_reload,
  duplicate: m.browser_duplicate,
  copyAddress: m.browser_copy_address,
  openInSplit: m.browser_open_in_split,
  pin: m.browser_pin,
  unpin: m.browser_unpin,
  mute: m.browser_mute,
  unmute: m.browser_unmute,
  close: m.browser_close,
  closeOthers: m.browser_close_others,
  closeGroup: m.browser_close_group,
  reopen: m.browser_reopen_closed_tab,
};

/** A viewer can do these actions, because they change no page. */
const viewerTabActions = new Set<BrowserTabAction>([
  "copyAddress",
  "openInSplit",
  "mute",
  "unmute",
]);

/** The menu of a tab in the strip. */
export function browserTabMenu(
  { tab, can, hasOthers, hasClosed, readOnly, shortcuts = {}, onAction }: BrowserTabMenuOptions,
  locale: Locale = getLocale()
): MenuTreeNode[] {
  // Only the operator's own tabs can be pinned. A group keeps the tabs of its agent together.
  const own = tab.group.key === "operator";
  const disabled: Partial<Record<BrowserTabAction, boolean>> = {
    close: tab.canClose === false,
    closeOthers: !hasOthers,
    reopen: !hasClosed,
  };
  const hints: Partial<Record<BrowserTabAction, string>> = {
    reload: shortcuts.reload,
    close: shortcuts.close,
    reopen: shortcuts.reopen,
  };
  const item = (action: BrowserTabAction): MenuTreeNode[] =>
    can.has(action)
      ? [
          {
            kind: "item",
            id: action,
            label: tabLabels[action]({}, { locale }),
            hint: hints[action],
            disabled: disabled[action] || (readOnly && !viewerTabActions.has(action)),
            onSelect: () => onAction(action),
          },
        ]
      : [];
  return tidyMenuTree([
    ...item("reload"),
    ...item("duplicate"),
    ...item("copyAddress"),
    ...item("openInSplit"),
    separator("state"),
    ...(own ? item(tab.pinned ? "unpin" : "pin") : []),
    ...(tab.sound ? item(tab.sound === "muted" ? "unmute" : "mute") : []),
    separator("close"),
    ...item("close"),
    ...item("closeOthers"),
    ...(own ? [] : item("closeGroup")),
    ...item("reopen"),
  ]);
}

export type BrowserGroupAction = "openSession" | "toggle" | "close";

export interface BrowserGroupMenuOptions {
  collapsed: boolean;
  /** The actions that this group has. A group of an extension has no session. */
  can: ReadonlySet<BrowserGroupAction>;
  readOnly?: boolean;
  onAction: (action: BrowserGroupAction) => void;
}

/** The menu of the name of a group. */
export function browserGroupMenu(
  { collapsed, can, readOnly, onAction }: BrowserGroupMenuOptions,
  locale: Locale = getLocale()
): MenuTreeNode[] {
  const toggle = collapsed ? m.browser_expand_group : m.browser_collapse_group;
  const rows = [
    { action: "openSession", label: m.browser_open_session({}, { locale }) },
    { action: "toggle", label: toggle({}, { locale }) },
    { action: "close", label: m.browser_close_group({}, { locale }), disabled: readOnly },
  ] as const;
  return tidyMenuTree(
    rows
      .filter(row => can.has(row.action))
      .flatMap((row): MenuTreeNode[] => [
        separator("before-" + row.action),
        {
          kind: "item",
          id: row.action,
          label: row.label,
          disabled: "disabled" in row ? row.disabled : undefined,
          onSelect: () => onAction(row.action),
        },
      ])
  );
}
