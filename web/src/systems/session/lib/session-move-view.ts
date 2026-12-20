import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_management";
/**
 * View models for "Continue on another computer": the shapes the move dialog, the agent's move
 * card, the moved banner and the release dialog render. Containers build them from the preflight,
 * move and release-preview reads; prototypes and stories build them from fixtures.
 */
import type {
  ComputerIconKind,
  ComputerPlatform,
  ComputerStatus,
} from "@/systems/computers/mocks/remote-computers-types";

/** A computer as the move surfaces name it: mark plus name, never a bare id. */
export interface SessionMoveComputer {
  name: string;
  platform: ComputerPlatform;
  iconKind: ComputerIconKind;
}

/** A non-blocking permission grant that could not be carried to the target. */
export interface SessionMovePermissionWarning {
  code: string;
  /** Base name of the extra directory that was skipped. */
  path?: string;
}

export type MoveChild = { id: string; title: string } & (
  | { kind: "side"; parentId: string }
  | { kind: "subagent"; subagentId: string }
  | { kind: "session"; unverified: boolean }
);

/** One linked computer the session can move to, or a visible row that says why it cannot. */
export interface SessionMoveTargetRow extends SessionMoveComputer {
  computerId: string;
  status: ComputerStatus;
  /** The project folder on this computer; `null` when it has no copy of the project yet. */
  projectPath: string | null;
  /** Why the row cannot be chosen. The row stays visible with this sentence. */
  refusal: string | null;
  /** Extra workspace grants the target could not represent; the move continues without them. */
  permissionWarnings?: readonly SessionMovePermissionWarning[];
  /** The computer this client runs on (a move back from a remote computer). */
  isThisComputer?: boolean;
  /** The computer has no copy of the project: it clones the origin first (US-008). */
  clone?: { originUrl: string; path: string } | null;
  /** The branch is checked out in the project root there, so the session uses a new name (Q20). */
  derivedBranch?: { branch: string; derived: string } | null;
  /** The session's model is not available there (US-003.EC-5). */
  runtimeFallback?: { model: string; fallback: string } | null;
  /** This session's kept worktree there holds the branch: "Release and move" (US-009.EC-2). */
  releaseHold?: SessionMoveReleaseHold | null;
  /** The profile the session gets there when the operator picks none (BR-12). */
  defaultProfile?: string | null;
}

/**
 * A file in a kept worktree that the move did not carry. The release preview names the path only:
 * it reports no line counts (`ReleaseCheckoutDifference`).
 */
export interface SessionReleaseCheckoutFile {
  path: string;
}

/** The kept worktree on the target that holds the session's branch. */
export interface SessionMoveReleaseHold {
  branch: string;
  /** Files in that worktree that the move does not bring. They are deleted after the move. */
  files: readonly SessionReleaseCheckoutFile[];
  /** Ignored items deleted with that worktree. */
  ignoredCount: number;
}

/** A process or terminal that stops before the copy. */
export interface SessionMoveWriter {
  id: string;
  /** Short name, for example "dev server" or "Terminal 2". */
  name: string;
  command: string;
  /** A process or an integrated terminal; it picks the row icon. */
  kind?: "process" | "terminal";
  /** Started after the operator confirmed (Q21). */
  isNew?: boolean;
}

/** What moves: the same facts the target shows after arrival. */
export interface SessionMoveCapture {
  branch: string;
  unpushedCommits: number;
  changedFiles: number;
  /** Line counts, when the source reported them. The preflight reports files only. */
  additions?: number;
  deletions?: number;
  /** Size of the copy, for example "4.2 MB". */
  sizeLabel: string;
}

/** A note the dialog shows only when it is true for this move. */
export type SessionMoveNote =
  | { kind: "ignored-not-copied" }
  | { kind: "ignored-deleted"; count: number; sizeLabel: string; partial?: boolean }
  | { kind: "checkout-keeps-changes" }
  | { kind: "derived-branch"; branch: string; derived: string }
  | { kind: "runtime-fallback"; model: string; fallback: string }
  | { kind: "clone"; originUrl: string; path: string }
  | { kind: "pull-request"; label: string }
  | { kind: "monitors-cancelled"; count: number }
  | { kind: "labels-stay" }
  | { kind: "after-turn" };

export type SessionMoveNoteTone = "neutral" | "warning";

/** Warnings about data that is deleted use the warning tone; every other note stays neutral. */
export function sessionMoveNoteTone(note: SessionMoveNote): SessionMoveNoteTone {
  return note.kind === "ignored-deleted" ? "warning" : "neutral";
}

/** The note sentence, from `_uiux.md` S2. `source` and `target` are computer names. */
export function sessionMoveNoteText(
  note: SessionMoveNote,
  source: string,
  target: string,
  locale: Locale = getLocale()
): string {
  switch (note.kind) {
    case "ignored-not-copied":
      return m.session_management_ignored_files_such_as_env_are_not_copied({}, { locale });
    case "ignored-deleted": {
      const size = note.partial
        ? m.session_management_at_least_size_label({ size_label: note.sizeLabel }, { locale })
        : note.sizeLabel;
      return m.session_management_count_ignored_items_size_in_the_worktree_on(
        {
          count: note.count,
          size,
          source,
          target,
        },
        { locale }
      );
    }
    case "checkout-keeps-changes":
      return m.session_management_your_checkout_on_source_keeps_its_current_changes(
        {
          source,
          source1: source,
        },
        { locale }
      );
    case "derived-branch":
      return m.session_management_branch_is_checked_out_in_the_project_root(
        {
          branch: note.branch,
          target,
          derived: note.derived,
        },
        { locale }
      );
    case "runtime-fallback":
      return m.session_management_model_is_not_available_on_target_the_session(
        {
          model: note.model,
          target,
          fallback: note.fallback,
        },
        { locale }
      );
    case "clone":
      return m.session_management_target_clones_origin_url_into_path(
        {
          target,
          origin_url: note.originUrl,
          path: note.path,
        },
        { locale }
      );
    case "pull-request":
      return m.session_management_label_is_watched_again_on_target(
        { label: note.label, target },
        { locale }
      );
    case "monitors-cancelled":
      return m.session_management_count_monitors_are_cancelled_the_agent_is_told(
        {
          count: note.count,
        },
        { locale }
      );
    case "labels-stay":
      return m.session_management_labels_stay_on_source({ source }, { locale });
    case "after-turn":
      return m.session_management_the_agent_is_working_the_session_moves_after({}, { locale });
  }
}

/**
 * The ignored files of the session's checkout, from the preflight capture (Q19, D-R1-2). The
 * count and size leave out top-level folders the project setup makes again, such as
 * `node_modules`. `regenerablePresent` names those that exist.
 */
export interface SessionMoveIgnoredFacts {
  runsInWorkspaceRoot: boolean;
  entries: number;
  sizeLabel: string;
  /** The size is a lower bound: the scan stopped early. */
  partial: boolean;
  regenerablePresent: readonly string[];
}

/**
 * The capture notes (`_uiux.md` S2). Ignored files are never copied. A managed worktree warns
 * that its counted ignored items go when the worktree is removed. A workspace-root session keeps
 * its checkout and gets no warning (UT-066).
 */
export function sessionMoveIgnoredNotes(facts: SessionMoveIgnoredFacts): SessionMoveNote[] {
  const notes: SessionMoveNote[] = [];
  if (facts.runsInWorkspaceRoot) notes.push({ kind: "checkout-keeps-changes" });
  else if (facts.entries > 0) {
    notes.push({
      kind: "ignored-deleted",
      count: facts.entries,
      sizeLabel: facts.sizeLabel,
      partial: facts.partial,
    });
  }
  if (facts.entries > 0 || facts.regenerablePresent.length > 0) {
    notes.push({ kind: "ignored-not-copied" });
  }
  return notes;
}

/**
 * The "About what moves" help of the agent's card, in the dialog's note words (BR-10). Ignored
 * files never move. Only a workspace-root checkout keeps them on the source. A managed worktree
 * deletes its counted ignored items when the source removes it.
 */
export function sessionMoveCaptureHelp(
  notes: readonly SessionMoveNote[],
  source: string,
  target: string,
  locale: Locale = getLocale()
): string {
  const lines = [sessionMoveNoteText({ kind: "ignored-not-copied" }, source, target, locale)];
  for (const note of notes) {
    if (note.kind === "checkout-keeps-changes") {
      lines.push(
        m.session_management_they_stay_in_your_checkout_on_source({ source }, { locale }),
        sessionMoveNoteText(note, source, target, locale)
      );
    } else if (note.kind === "ignored-deleted") {
      lines.push(sessionMoveNoteText(note, source, target, locale));
    }
  }
  lines.push(m.session_management_your_copy_on_source_stays_readable({ source }, { locale }));
  return lines.join(" ");
}

/**
 * A move the session status line shows: `after-turn` waits for the running turn, `review` asks
 * again because the writers changed (Q21), `moving` runs, and `waiting` is committed and waits
 * for the target to start the session.
 */
export type SessionMoveStatusPhase = "after-turn" | "review" | "moving" | "waiting";

/**
 * The agent's move card (ADR-007 §1). Live statuses render the dock card. Settled statuses leave
 * a receipt row in the transcript.
 */
export type SessionMoveRequestStatus =
  | "proposed"
  | "confirming"
  | "pending-after-turn"
  | "writers-changed"
  | "moving"
  | "refused"
  | "dismissed"
  | "dismissed-by-message"
  | "superseded"
  | "closed"
  | "failed"
  | "expired"
  | "moved";

/** Why the source kept its worktree after the move (`worktree.reason`). */
export type SessionMovedWorktreeReason =
  | "changed_after_move"
  | "shared"
  | "cleanup_failed"
  | "changed_after_release_preview";

/** The kept-worktree sentence of the moved banner (`_uiux.md` S5). */
export function sessionMovedWorktreeText(
  reason: SessionMovedWorktreeReason,
  source: string,
  locale: Locale = getLocale()
): string {
  switch (reason) {
    case "changed_after_move":
      return m.session_management_worktree_kept_on_source_files_changed_after_the(
        { source },
        { locale }
      );
    case "shared":
      return m.session_management_worktree_kept_on_source_another_session_uses_it(
        { source },
        { locale }
      );
    case "cleanup_failed":
      return m.session_management_worktree_kept_on_source_it_could_not_be({ source }, { locale });
    case "changed_after_release_preview":
      return m.session_management_worktree_kept_on_source_it_changed_after_you(
        { source },
        { locale }
      );
  }
}

/** A profile on the target computer: the id the move sends and the name the line shows. */
export interface SessionMoveProfileOption {
  id: string;
  name: string;
}

/** How the target profile line reads and changes (C3). `value` is the chosen profile id. */
export interface SessionMoveProfileChoice {
  value: string;
  options: readonly SessionMoveProfileOption[];
  onChange: (profileId: string) => void;
}

/** The chosen profile's name, or its id when the list does not name it. */
export function sessionMoveProfileName(choice: SessionMoveProfileChoice): string {
  return choice.options.find(option => option.id === choice.value)?.name ?? choice.value;
}

/** `choose` picks a computer; `writers-changed` asks again (Q21); `progress` and `failed` run it. */
export type SessionMoveDialogPhase = "choose" | "writers-changed" | "progress" | "failed";

/**
 * Why the writer list on screen is new: `changed` after `409 move_writers_changed` at start or at
 * the first review, `changed-again` when the review itself went stale.
 */
export type SessionMoveWritersNotice = "changed" | "changed-again";

/** A notice line that applies only to this arrival (`_uiux.md` S4). */
export type SessionMoveArrivalLine =
  | { kind: "derived-branch"; branch: string; derived: string }
  | { kind: "setup-failed"; error: string }
  | { kind: "runtime-fallback"; model: string; fallback: string }
  | { kind: "pull-request"; label: string; watched: boolean }
  | { kind: "monitors-cancelled"; names: readonly string[] };
