import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_management";
/**
 * The move dialog's view model (`_uiux.md` S2, UT-062): which computer is chosen, whether the
 * move can start, the primary label and the notes that apply to the chosen computer. Containers
 * build the rows from the preflight read. Stories and prototypes build them from fixtures.
 */
import {
  sessionMoveIgnoredNotes,
  type SessionMoveIgnoredFacts,
  type SessionMoveNote,
  type SessionMoveReleaseHold,
  type SessionMoveTargetRow,
} from "./session-move-view";

export interface SessionMoveDialogModelInput {
  targets: readonly SessionMoveTargetRow[];
  selectedId: string | null;
  /** The ignored files of the session's checkout; null while preflight reads. */
  ignored?: SessionMoveIgnoredFacts | null;
  /** A turn runs: the move waits for it (US-006). */
  turnRunning?: boolean;
  /** The pull request the target watches again, for example "PR #412" (US-018). */
  pullRequestLabel?: string | null;
  /** Monitors that do not move. They are cancelled and the agent is told. */
  monitorsCancelled?: number;
  /** The root session carries labels that stay with the source computer (`_uiux.md` §G). */
  hasLabels?: boolean;
}

export interface SessionMoveDialogModel {
  /** No other computer is linked: the dialog shows the empty state. */
  empty: boolean;
  target: SessionMoveTargetRow | null;
  /** A selectable computer is chosen. An offline or refused row never is. */
  canSubmit: boolean;
  /** "Move to {B}", "Add project and move" or "Release and move". */
  primaryLabel: string;
  notes: SessionMoveNote[];
  releaseHold: SessionMoveReleaseHold | null;
  /** The target profile line's default (BR-12). */
  defaultProfile: string | null;
}

/** A row the operator can choose: it has no refusal. */
export function isSessionMoveTargetSelectable(row: SessionMoveTargetRow): boolean {
  return row.refusal === null;
}

/**
 * The computer to preselect: the preferred one when it can take the session (the agent named
 * it), else the first one that can. Null when none can.
 */
export function sessionMoveInitialTarget(
  targets: readonly SessionMoveTargetRow[],
  preferredId: string | null = null
): string | null {
  const preferred = targets.find(row => row.computerId === preferredId);
  if (preferred && isSessionMoveTargetSelectable(preferred)) return preferred.computerId;
  return targets.find(isSessionMoveTargetSelectable)?.computerId ?? null;
}

function primaryLabelOf(target: SessionMoveTargetRow | null, locale: Locale = getLocale()): string {
  if (!target) return m.session_management_move({}, { locale });
  if (target.releaseHold) return m.session_management_release_and_move({}, { locale });
  if (target.clone) return m.session_management_add_project_and_move({}, { locale });
  return m.session_management_move_target({ name: target.name }, { locale });
}

/** Notes for the chosen computer, in reading order. The dialog shows only what is true. */
function notesOf(
  input: SessionMoveDialogModelInput,
  target: SessionMoveTargetRow | null
): SessionMoveNote[] {
  const notes: SessionMoveNote[] = [];
  if (input.turnRunning) notes.push({ kind: "after-turn" });
  if (target?.clone) notes.push({ kind: "clone", ...target.clone });
  if (target?.derivedBranch) notes.push({ kind: "derived-branch", ...target.derivedBranch });
  if (target?.runtimeFallback) notes.push({ kind: "runtime-fallback", ...target.runtimeFallback });
  if (input.ignored) notes.push(...sessionMoveIgnoredNotes(input.ignored));
  if (input.pullRequestLabel) notes.push({ kind: "pull-request", label: input.pullRequestLabel });
  if (input.monitorsCancelled && input.monitorsCancelled > 0) {
    notes.push({ kind: "monitors-cancelled", count: input.monitorsCancelled });
  }
  if (input.hasLabels) {
    notes.push({ kind: "labels-stay" });
  }
  return notes;
}

export function sessionMoveDialogModel(
  input: SessionMoveDialogModelInput,
  locale: Locale = getLocale()
): SessionMoveDialogModel {
  const target = input.targets.find(row => row.computerId === input.selectedId) ?? null;
  const selectable = target !== null && isSessionMoveTargetSelectable(target);
  const chosen = selectable ? target : null;
  return {
    empty: input.targets.length === 0,
    target,
    canSubmit: selectable,
    primaryLabel: primaryLabelOf(chosen, locale),
    notes: notesOf(input, chosen),
    releaseHold: chosen?.releaseHold ?? null,
    defaultProfile: chosen?.defaultProfile ?? null,
  };
}
