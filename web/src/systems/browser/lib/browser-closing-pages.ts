/** How long a close without an answer can keep the control of its page. */
export const CLOSE_HOLD_MS = 10_000;

/** The closes that did not end yet, by the key of their tab. */
const closing = new Map<string, Promise<unknown>>();

/**
 * Names the close that a page waits for. The end of a stream releases the control of its page, so
 * a waiting agent would get a page that is about to close.
 */
export function pageCloses(key: string, close: Promise<unknown>) {
  closing.set(key, close);
  const end = () => {
    if (closing.get(key) === close) closing.delete(key);
  };
  void close.then(end, end);
}

export function pageClose(key: string) {
  return closing.get(key);
}

/** Ends a connection after `close`, or after the limit. */
export function disconnectAfter(close: Promise<unknown>, socket: WebSocket) {
  const end = () => {
    clearTimeout(limit);
    socket.close();
  };
  const limit = setTimeout(end, CLOSE_HOLD_MS);
  void close.then(end, end);
}
