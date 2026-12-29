/** A new view cancels the remaining closes, except for the view reserved for a Leave prompt. */
export type BeginCloseWatch = () => {
  current(): boolean;
  reservePrompt(id: string): void;
};

/** What a window that shows a Browser does for the shell's own tab chords. */
export interface BrowserWindowCommands {
  /** Closes the page on screen, and the window with its last page. False when it shows no page. */
  closePage: () => boolean;
  /** Close the personal pages only when the last view of their Browser closes. */
  closeWithWindow?: (closed: Promise<boolean>, beginWatch: BeginCloseWatch) => Promise<void>;
  /** Shows Start with its address in focus. False when this window cannot open a page. */
  newPage: () => boolean;
  /** Returns the last page closed in this Browser. */
  reopenPage: () => void;
}

const commands = new Map<string, BrowserWindowCommands>();

/** The mounted Browser window answers for its id until the returned release runs. */
export function registerBrowserWindowCommands(windowId: string, entry: BrowserWindowCommands) {
  commands.set(windowId, entry);
  return () => {
    if (commands.get(windowId) === entry) commands.delete(windowId);
  };
}

export function browserWindowCommands(windowId: string | null) {
  return windowId === null ? undefined : commands.get(windowId);
}
