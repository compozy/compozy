import * as m from "@compozy/i18n/messages/workspace";
import {
  WORKTREE_ERROR_CODES,
  type WorktreeRefusal,
  type WorktreeRemovalRisk,
} from "../lib/worktree-refusal";

/**
 * Which removal state the dialog is in. Driven entirely by the daemon's decoded
 * refusal plus the explicit force escalation — never by client guesswork about
 * whether a tree looks dirty.
 */
export type WorktreeRemoveStage =
  | "clean"
  | "bound-idle"
  | "bound-running"
  | "dirty-refusal"
  | "orphaned"
  | "force"
  | "downgrade";

export function resolveRemoveStage(
  refusal: WorktreeRefusal | null,
  forceRequested: boolean,
  boundSessions: { running: number; idle: number }
): WorktreeRemoveStage {
  if (forceRequested) return "force";
  if (refusal?.code === WORKTREE_ERROR_CODES.sessionActive) return "bound-running";
  if (refusal?.code === WORKTREE_ERROR_CODES.checkoutOrphaned) return "orphaned";
  if (
    refusal?.code === WORKTREE_ERROR_CODES.dirtyRequiresForce ||
    refusal?.code === WORKTREE_ERROR_CODES.unpushedRequiresForce
  ) {
    // A branch that also exists on a remote downgrades to an informational
    // note: the commits are recoverable, so a single confirm is honest. The
    // daemon may signal this on the refusal or inside the risk block.
    return refusal.downgrade || refusal.risk?.existsOnRemote ? "downgrade" : "dirty-refusal";
  }
  if (boundSessions.running > 0) return "bound-running";
  if (boundSessions.idle > 0) return "bound-idle";
  return "clean";
}

/** Titles quote the record label — never the branch, which is not deleted. */
export function removeDialogTitle(stage: WorktreeRemoveStage, worktreeName: string): string {
  switch (stage) {
    case "bound-running":
      return m.workspace_a_session_is_mid_turn_in_worktree_name({ worktree_name: worktreeName });
    case "dirty-refusal":
      return m.workspace_worktree_name_holds_work_that_exists_nowhere_else({
        worktree_name: worktreeName,
      });
    case "orphaned":
      return m.workspace_worktree_name_lost_its_git_metadata({ worktree_name: worktreeName });
    default:
      return m.workspace_remove_worktree_name_from_disk_this_cannot_be({
        worktree_name: worktreeName,
      });
  }
}

export function removeDialogDescription(
  stage: WorktreeRemoveStage,
  branch: string,
  risk: WorktreeRemovalRisk | null,
  deleteBranch = false
): string {
  switch (stage) {
    case "bound-running":
      return m.workspace_nothing_was_removed_removal_waits_until_the_turn();
    case "dirty-refusal":
      return m.workspace_nothing_was_removed_commit_push_the_work_out();
    case "orphaned":
      return m.workspace_nothing_was_removed_its_git_link_is_gone();
    case "force":
      if (risk && risk.leftoverFiles > 0) return orphanedForceDescription(risk);
      return risk
        ? m.workspace_permanent({
            files:
              risk.changedFiles === 1
                ? m.workspace_changed_one()
                : m.workspace_changed_many({ count: risk.changedFiles }),
            insertions: risk.insertions,
            deletions: risk.deletions,
            commits:
              risk.unpushedCommits === 1
                ? m.workspace_unpushed_one()
                : m.workspace_unpushed_many({ count: risk.unpushedCommits }),
          })
        : m.workspace_this_deletes_work_that_was_never_pushed_anywhere();
    default:
      return deleteBranch
        ? m.workspace_the_worktree_directory_is_deleted_then_the_local({ branch })
        : m.workspace_the_worktree_directory_is_deleted_the_branch_branch({ branch });
  }
}

function orphanedForceDescription(risk: WorktreeRemovalRisk): string {
  const files =
    risk.leftoverFiles === 1
      ? m.workspace_leftover_one()
      : m.workspace_leftover_many({ count: risk.leftoverFiles });
  const commits =
    risk.unpushedCommits > 0
      ? risk.unpushedCommits === 1
        ? m.workspace_detached_one()
        : m.workspace_detached_many({ count: risk.unpushedCommits })
      : "";
  return m.workspace_files_commits_are_deleted_permanently_and_gits_entry({ files, commits });
}

export function boundIdleNote(idleSessions: number): string {
  return idleSessions === 1
    ? m.workspace_idle_one()
    : m.workspace_idle_many({ count: idleSessions });
}
