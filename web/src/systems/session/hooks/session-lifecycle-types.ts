import type { ComputerId } from "@/lib/computer-scope";
import type { useDeleteSession } from "./use-session-actions";
import type { SessionProcessPolicy } from "../adapters/session-processes-api";
import type { SessionBatchResult } from "../lib/session-batch";
import type { SessionChildrenChoice, SessionChildrenScope } from "../lib/session-tree";
import type { SubagentSelectionEntry } from "../lib/subagent-selection";
import type { SessionPayload } from "../types";
import type { SessionLaterConfirmation } from "./use-session-later-actions";

export type SessionLifecycleOptions = Parameters<typeof useDeleteSession>[0] & {
  /** The host whose lifetime owns archive requests, independent of their targets. */
  archiveRequestOwnerId?: string;
  /** Each session this host archived, single or batched, once the daemon confirmed it. */
  onArchiveSuccess?: (session: SessionPayload) => void | Promise<void>;
  /** Each session this host moved to Later, single or batched, once the daemon confirmed it. */
  onLaterSuccess?: (session: SessionPayload) => void;
  /** Resolves which computer owns a session row; defaults to row provenance or local. */
  computerOf?: (session: SessionPayload) => ComputerId | undefined;
  /** Display name for a remote computer id when reporting multi-computer batch failures. */
  computerNameOf?: (computerId: ComputerId) => string | undefined;
};

export type SessionLifecycleAction =
  | "mark-seen"
  | "make-top-level"
  | "move-under"
  | "rename"
  | "stop"
  | "archive"
  | "unarchive"
  | "delete"
  | "later"
  | "back-from-later"
  | "pin"
  | "unpin";

export interface SessionProcessChoice {
  action: "stop" | "archive";
  sessions: readonly SessionPayload[];
  scope?: SessionChildrenScope;
  read?: { pending: boolean; onRetry?: () => void };
  run: (processes?: SessionProcessPolicy, withChildren?: boolean) => void;
}

/** The receipts of a session batch that ran; empty when no selected session was eligible. */
export type SessionBatchSettled = (results: readonly SessionBatchResult[]) => void;

/** What a selection adds to a lifecycle batch besides its sessions. */
export interface SessionBatchExtras {
  onSettled?: SessionBatchSettled;
  /** The selection's other skips, by reason, for the batch's receipt. */
  skipped?: ReadonlyMap<string, number>;
}

export interface SessionLifecycleActionHandlers {
  pendingAction: SessionLifecycleAction | null;
  /** Every session a pending action is working on; a parallel batch lists each running target. */
  pendingSessionIds: readonly string[];
  onStop: (session: SessionPayload) => void;
  onRename: (session: SessionPayload) => void;
  onArchive: (session: SessionPayload) => void;
  onUnarchive: (session: SessionPayload) => void;
  onDelete: (session: SessionPayload) => void;
  /**
   * `onSettled` receives the batch's receipts once it ran. A canceled confirmation never calls
   * it, so work that joins the batch (a selection's subagent half) runs only when accepted.
   */
  onStopMany?: (sessions: readonly SessionPayload[], onSettled?: SessionBatchSettled) => void;
  onArchiveMany?: (sessions: readonly SessionPayload[], onSettled?: SessionBatchSettled) => void;
  /** `skipped` adds the selection's other skips to the batch's receipt. */
  onUnarchiveMany?: (
    sessions: readonly SessionPayload[],
    skipped?: ReadonlyMap<string, number>
  ) => void;
  /** Opens Move to Later; absent where the host renders no Later dialog. */
  onMoveToLater?: (session: SessionPayload) => void;
  /** `skipped` adds the selection's other skips (its subagent rows) to the batch's receipt. */
  onMoveToLaterMany?: (
    sessions: readonly SessionPayload[],
    skipped?: ReadonlyMap<string, number>
  ) => void;
  onBackFromLater?: (session: SessionPayload) => void;
  onBackFromLaterMany?: (sessions: readonly SessionPayload[]) => void;
  /** Clears a dismissible Needs you; absent where the host offers no Mark as seen. */
  onMarkSeen?: (session: SessionPayload) => void;
  onMarkFamilySeen?: (session: SessionPayload) => void;
  onMarkSeenMany?: (sessions: readonly SessionPayload[]) => void;
  onMakeTopLevelMany?: (sessions: readonly SessionPayload[]) => void;
  /** Moves every selected session that can go under `parent` there; the rest are skipped. */
  onMoveUnderMany?: (sessions: readonly SessionPayload[], parent: SessionPayload) => void;
  /** `subagents` join the same confirmation and delete through the subagent route. */
  onDeleteMany?: (
    sessions: readonly SessionPayload[],
    onSelectionChange?: (remainingIds: readonly string[]) => void,
    subagents?: readonly SubagentSelectionEntry[]
  ) => void;
  /**
   * Nests a top-level session under `parent` (dropped onto its row); absent where the host
   * cannot move lineage, which also hides the row menu's Move under….
   */
  onAdopt?: (session: SessionPayload, parent: SessionPayload) => void;
  /** Returns a nested child to the top level; the row menu's Make top-level. */
  onMakeTopLevel?: (session: SessionPayload) => void;
  /** Pin to top and Unpin; a session list adds them, a board card has none. */
  onPin?: (session: SessionPayload) => void;
  onUnpin?: (session: SessionPayload) => void;
}

/** The subagent rows a session delete confirmation also removes, with their receipts. */
export interface SessionDeleteSubagentRows {
  entries: readonly SubagentSelectionEntry[];
  results: readonly SessionBatchResult[];
}

export interface SessionDeleteConfirmation {
  sessions?: readonly SessionPayload[];
  results?: readonly SessionBatchResult[];
  onRetry?: () => void;
  open: boolean;
  session: SessionPayload | null;
  isDeleting: boolean;
  /** Present when the targets have child sessions to include. */
  childSessions?: SessionChildrenChoice;
  /** Prepared process count, frozen for the confirmation lifetime. */
  processCount: number;
  /** A single target has side chats (open or closed), which are deleted with it. */
  sideChats?: boolean;
  /** A mixed selection's subagents: counted in this confirmation, deleted through their route. */
  subagents?: SessionDeleteSubagentRows;
  onOpenChange: (open: boolean) => void;
  /** `processes` answers what happens to running processes; absent when none run. */
  onConfirm: (processes?: SessionProcessPolicy) => void;
}

/**
 * The stop/archive question a list asks while its targets have processes
 * running: stop them too, keep them, or cancel. Hosts render it with
 * `SessionProcessChoiceDialog`.
 */
export interface SessionProcessChoiceConfirmation {
  open: boolean;
  action: "stop" | "archive";
  sessionCount: number;
  processCount: number;
  ports: readonly number[];
  /** Present when the targets have child sessions to include. */
  childSessions?: SessionChildrenChoice;
  onOpenChange: (open: boolean) => void;
  onChoose: (processes?: SessionProcessPolicy, includeChildren?: boolean) => void;
}

export interface SessionRenameConfirmation {
  open: boolean;
  session: SessionPayload | null;
  isRenaming: boolean;
  onOpenChange: (open: boolean) => void;
  onConfirm: (name: string) => void;
}

export interface UseSessionLifecycleActionsResult {
  actions: SessionLifecycleActionHandlers;
  batchResults: readonly SessionBatchResult[];
  deleteDialog: SessionDeleteConfirmation;
  processDialog: SessionProcessChoiceConfirmation;
  renameDialog: SessionRenameConfirmation;
  laterDialog: SessionLaterConfirmation;
}
