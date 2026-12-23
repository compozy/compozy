/** Closes something inside a window. False when only the window itself is left to close. */
export type WindowCloseHandler = () => boolean;

const handlers = new Map<string, WindowCloseHandler>();

/** The mounted app answers Close window for its window until the returned release runs. */
export function registerWindowCloseHandler(windowId: string, handler: WindowCloseHandler) {
  handlers.set(windowId, handler);
  return () => {
    if (handlers.get(windowId) === handler) handlers.delete(windowId);
  };
}

/** Lets the app of a window close its own part first, such as a file tab. */
export function closeInsideWindow(windowId: string): boolean {
  return handlers.get(windowId)?.() ?? false;
}
