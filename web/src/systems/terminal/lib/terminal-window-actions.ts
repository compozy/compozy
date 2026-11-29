import type { TerminalSelectionRange } from "@compozy/ui";

import type { TerminalInputRequest } from "../types";

/** A ready worktree of the window's project: New can start a terminal in it. */
export interface TerminalNewWorktree {
  id: string;
  label: string;
  /** The checkout path. The head names the worktree a terminal's `cwd` sits in. */
  path?: string;
}

/** The worktree whose checkout holds `cwd`, by name; `undefined` for the project root. */
export function terminalWorktreeLabel(
  cwd: string,
  worktrees: readonly TerminalNewWorktree[] | undefined
): string | undefined {
  const match = worktrees?.find(worktree => {
    const root = worktree.path?.replace(/\/+$/, "");
    return root !== undefined && root !== "" && (cwd === root || cwd.startsWith(`${root}/`));
  });
  return match?.label;
}

/**
 * What the window asks its host to do.
 *
 * Only operations hosted outside the live terminal connection: creating and
 * closing terminals, stopping a program, answering a question, and opening
 * Settings. Input, resize, and stream acknowledgements stay on the socket.
 */
export interface TerminalWindowActions {
  /** Creates a terminal for this window. */
  onOpenTerminal?: () => void;
  /**
   * Identifies the last create this window asked for that was refused (its
   * submission time), or `null`. A window that claimed a freed slot at the cap
   * falls back to its empty state once a refusal newer than its claim arrives.
   */
  openTerminalRefusal?: number | null;
  /** Retargets the host route to a terminal the id-less window adopted. */
  retargetTerminal?: (terminalId: string) => void;
  /**
   * Opens another terminal beside this one — a new OS window joining this
   * frame as a tab. Without it the head's New falls back to `onOpenTerminal`,
   * which retargets the current window.
   */
  onOpenTerminalTab?: () => void;
  /**
   * Opens another terminal tab in a worktree of the window's project, or in
   * the project root for `null`. New offers it only with `newTerminalWorktrees`.
   */
  onOpenTerminalTabIn?: (worktreeId: string | null) => void;
  /**
   * The project's ready worktrees. New offers them, and the head names the one
   * a terminal runs in. With none, New opens in the project root at once.
   */
  newTerminalWorktrees?: readonly TerminalNewWorktree[];
  /**
   * Closes a terminal from the limit dialog. Resolves `true` once the daemon
   * closed it and `false` when it refused, so a window waiting on that slot
   * can return to the dialog instead of waiting for a slot that never frees.
   */
  onCloseTerminal: (terminalId: string) => Promise<boolean>;
  /** True while a close is already on its way to the daemon. */
  closePending?: boolean;
  onStop: (terminalId: string) => void;
  onWait: (terminalId: string) => void;
  onStopRecording?: (terminalId: string) => void;
  onAnswerInputRequest: (request: TerminalInputRequest, input: string) => void;
  onRejectInputRequest: (request: TerminalInputRequest) => void;
  /**
   * What a selection can become. Required, all of it.
   *
   * Every branch the menu can reach has to be callable before the menu exists,
   * or a host that wires half of it ships visible items that do nothing. The
   * window has no opinion about *which* conversation a quote goes to — that is
   * the host's — but it will not offer the gesture until the host can answer.
   */
  onSendSelection: (terminalId: string, selection: TerminalSelectionRange) => void;
  onCopySelection: (terminalId: string, selection: TerminalSelectionRange) => void;
  /** No conversation is open: the gesture offers a way in rather than failing. */
  onChooseSession: (terminalId: string, selection: TerminalSelectionRange) => void;
  onStartSession: (terminalId: string, selection: TerminalSelectionRange) => void;
  /** True while a conversation is open to send to. */
  hasActiveSession: boolean;
  /** Raising the cap lives in Settings; the window only points at it. */
  onOpenSettings?: () => void;
}
