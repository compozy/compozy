import type { TerminalViewHandle } from "@compozy/ui";
import type { KeyboardEvent, RefObject } from "react";

import type { TerminalPaneState } from "../stores/terminal-store";
import type { TerminalInfo } from "../types";
import { useTerminalAutofocus } from "./use-terminal-autofocus";
import { useTerminalPaneStatus } from "./use-terminal-pane-status";

export interface UseTerminalPaneSurfaceOptions {
  terminal: TerminalInfo;
  pane: TerminalPaneState | undefined;
  handleRef: RefObject<TerminalViewHandle | null>;
  /** The window that holds the pane has the focus. */
  focused: boolean;
  onRestart?: () => void;
}

/** What the pane shows of its terminal, and who has the keyboard while it does. */
export function useTerminalPaneSurface({
  terminal,
  pane,
  handleRef,
  focused,
  onRestart,
}: UseTerminalPaneSurfaceOptions) {
  const display = useTerminalPaneStatus(terminal, pane);
  const ended = display.exit !== null;
  const { paneRef, claimFocus } = useTerminalAutofocus(handleRef, focused, ended);
  // The log of a one-off command has no shell to start again.
  const restart = terminal.mode === "pty" ? onRestart : undefined;

  function restartOnEnter(event: KeyboardEvent<HTMLElement>) {
    if (!ended || !restart || !isPlainEnter(event)) return;
    // Only the grid answers. A button, the search field or a menu keeps its own Enter.
    const grid = event.currentTarget.querySelector('[data-slot="terminal-view"]');
    if (!(event.target instanceof Element) || !event.target.contains(grid)) return;
    if (handleRef.current?.getSelection()) return;
    event.preventDefault();
    restart();
  }

  return { display, ended, paneRef, claimFocus, restart, restartOnEnter };
}

export function isPlainEnter(event: KeyboardEvent): boolean {
  return (
    event.key === "Enter" &&
    !event.repeat &&
    !event.nativeEvent.isComposing &&
    !(event.metaKey || event.ctrlKey || event.altKey || event.shiftKey)
  );
}
