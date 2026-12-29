import type { TerminalSelectionRange } from "@compozy/ui";
import type { ReactNode } from "react";

import type { TerminalErrorPreview } from "./terminal-quote";
import type { TerminalDirectoryTarget, TerminalFileTarget } from "./terminal-links";
import type { TerminalInfo, TerminalInputRequest } from "../types";

/** A ready worktree of the window's project: New can start a terminal in it. */
export interface TerminalNewWorktree {
  id: string;
  label: string;
}

/** Restart opens a fresh shell. A PTY's shell field can contain an agent's executable. */
export interface TerminalRestart {
  terminalId: string;
  cwd: string;
  worktreeId: string | null;
  /** The session that owned the old shell. The new one stays with it. */
  sessionId?: string;
}

export interface TerminalDirectoryActions {
  cwd: string;
  label: string;
  onCopy: () => void;
  onOpen?: () => void;
  onRestart?: () => void;
}

/** The session behind a terminal that an agent opened, as the head names it. */
export interface TerminalOwnerSession {
  title: string;
  /** "Opened by {agent} on {computer}", when the agent runs on another computer. */
  openedBy?: string;
  /** The agent's face. The host draws it, because agents are not the terminal's to know. */
  mark?: ReactNode;
  /** Focuses the session window, or opens it. Absent for a session that this app cannot open. */
  onOpen?: () => void;
}

/** A ready worktree checkout of the window's project. The head names the one a terminal runs in. */
export interface TerminalWorktreeCheckout {
  id?: string;
  label: string;
  path: string;
  /** The profile that owns the worktree. */
  profile: string;
}

/**
 * The worktree whose checkout holds the terminal's `cwd`, by name. Only a
 * worktree of the terminal's own profile matches. `undefined` for the project root.
 */
export function terminalWorktreeLabel(
  terminal: Pick<TerminalInfo, "cwd" | "profile_name">,
  checkouts: readonly TerminalWorktreeCheckout[] | undefined
): string | undefined {
  const cwd = normalizeTerminalPath(terminal.cwd);
  const match = checkouts?.find(checkout => {
    if (checkout.profile !== terminal.profile_name) return false;
    const root = normalizeTerminalPath(checkout.path);
    return root !== "" && (cwd === root || cwd.startsWith(`${root}/`));
  });
  return match?.label;
}

/** One separator for POSIX and Windows paths, with no trailing separator. */
function normalizeTerminalPath(path: string): string {
  return path.replace(/\\/g, "/").replace(/\/+$/, "");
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
   * The project's ready worktrees that New offers. With none, New opens in the
   * project root at once.
   */
  newTerminalWorktrees?: readonly TerminalNewWorktree[];
  /**
   * The project's ready worktree checkouts of every readable profile. The head
   * names the one a terminal runs in, also when New offers no worktree.
   */
  terminalWorktrees?: readonly TerminalWorktreeCheckout[];
  workspaceRoot?: string;
  focused?: boolean;
  visible?: boolean;
  /** Closes this window. Offered once the terminal has ended. */
  onCloseWindow?: () => void;
  onRestartTerminal?: (source: TerminalRestart) => void;
  onOpenDirectory?: (target: TerminalDirectoryTarget) => void;
  onOpenFile?: (target: TerminalFileTarget) => void;
  getDroppedFilePath?: (file: File) => string;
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
  onStartRecording?: (terminalId: string) => void;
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
  onSendSelection: (
    sourceId: string,
    excerpt: TerminalSelectionRange | TerminalErrorPreview
  ) => void;
  onCopySelection: (terminalId: string, selection: TerminalSelectionRange) => void;
  /** No conversation is open: the gesture offers a way in rather than failing. */
  onChooseSession: (
    sourceId: string,
    excerpt: TerminalSelectionRange | TerminalErrorPreview
  ) => void;
  onStartSession: (
    sourceId: string,
    excerpt: TerminalSelectionRange | TerminalErrorPreview
  ) => void;
  /** True while a conversation is open to send to. */
  hasActiveSession: boolean;
  /** Raising the cap lives in Settings; the window only points at it. */
  onOpenSettings?: () => void;
}
