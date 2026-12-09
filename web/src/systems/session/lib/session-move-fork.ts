import type { SessionForkCodeSource } from "../adapters/session-move-pending-api";
import type { SessionPayload } from "../types";
import { sessionMoveIsSealed } from "./session-move-state";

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
