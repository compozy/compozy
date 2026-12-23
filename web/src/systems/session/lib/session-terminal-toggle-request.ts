/**
 * The `session.terminal.toggle` shortcut and palette command. The client op names the focused
 * window. That window is a session, or it is a terminal that a session shows beside itself, so a
 * second press of the same chord hides the terminal that the first press opened.
 */
export interface SessionTerminalToggleTarget {
  toggle: () => void;
  /** True when the window shows a terminal of this session. */
  holds: (windowId: string) => boolean;
}

const targets = new Map<string, SessionTerminalToggleTarget>();

export function requestSessionTerminalToggle(windowId: string): void {
  const target =
    targets.get(windowId) ?? [...targets.values()].find(candidate => candidate.holds(windowId));
  target?.toggle();
}

/** Registers one session window. It returns the function that removes it. */
export function subscribeSessionTerminalToggle(
  windowId: string,
  target: SessionTerminalToggleTarget
): () => void {
  targets.set(windowId, target);
  return () => {
    if (targets.get(windowId) === target) targets.delete(windowId);
  };
}
