/** Browser actions that can show a shortcut. */
export type BrowserShortcutAction =
  | "back"
  | "forward"
  | "reload"
  | "address"
  | "find"
  | "zoomIn"
  | "zoomOut"
  | "zoomReset"
  | "copy"
  | "paste"
  | "selectAll"
  | "newTab"
  | "close"
  | "reopen";

/** Labels of the effective keymap. An action without a shortcut has no entry. */
export type BrowserShortcutLabels = Partial<Record<BrowserShortcutAction, string>>;

/** The keys that the Browser window handles itself, before it receives the effective keymap. */
export const fixedBrowserShortcuts: BrowserShortcutLabels = {
  back: "⌘[",
  forward: "⌘]",
  reload: "⌘R",
  address: "⌘L",
  find: "⌘F",
  zoomIn: "⌘+",
  zoomOut: "⌘−",
  zoomReset: "⌘0",
  close: "⌘W",
};
