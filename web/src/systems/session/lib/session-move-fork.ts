import type { SessionDerivePreview } from "../adapters/session-derive-api";
import type { SessionPayload } from "../types";
import { sessionMoveIsSealed } from "./session-move-state";

/**
 * Where the fork of a moved copy takes its code (`worktree.ForkCode*`): the saved changes as of
 * the move, a kept worktree that matches them, a kept worktree that changed after the move, or
 * only the branch tip once the saved changes expired.
 */
export type SessionForkCodeSource =
  | "bundle"
  | "retained_matching"
  | "retained_changed"
  | "branch_tip";

const CODE_SOURCES: ReadonlySet<string> = new Set<SessionForkCodeSource>([
  "bundle",
  "retained_matching",
  "retained_changed",
  "branch_tip",
]);

function isForkCodeSource(value: string | undefined): value is SessionForkCodeSource {
  return value !== undefined && CODE_SOURCES.has(value);
}

/**
 * What the fork preview of a moved copy says about the fork: its code source and the new branch
 * it checks out. Null for an ordinary fork (`forked_from_moved` unset).
 */
export function forkMovedPreviewOf(
  preview: SessionDerivePreview | null | undefined
): { codeSource: SessionForkCodeSource; branch: string } | null {
  if (preview?.forked_from_moved !== true || !isForkCodeSource(preview.code_source)) return null;
  return { codeSource: preview.code_source, branch: preview.branch ?? "" };
}

/** The fork of a sealed copy, as the fork dialog shows it (`_uiux.md` S9). */
export interface SessionForkMovedCopyView {
  sourceName: string;
  targetName: string;
  branch: string;
  codeSource: SessionForkCodeSource;
  waiting: boolean;
}

/**
 * The moved-copy lines of the fork dialog, or null for an ordinary fork. The preview names the code
 * source and the new branch. Without them the dialog stays an ordinary fork.
 */
export function sessionForkMovedCopy(
  source: SessionPayload,
  preview: { codeSource: SessionForkCodeSource; branch: string } | null
): SessionForkMovedCopyView | null {
  const move = source.computer_move;
  if (!preview || !move || !sessionMoveIsSealed(move)) return null;
  return {
    sourceName: move.source.computer_name || move.source.computer_id,
    targetName: move.target.computer_name || move.target.computer_id,
    branch: preview.branch,
    codeSource: preview.codeSource,
    waiting: move.phase === "committed",
  };
}
