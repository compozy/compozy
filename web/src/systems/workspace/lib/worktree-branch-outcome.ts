import * as m from "@compozy/i18n/messages/workspace";
import type { WorktreeBranchOutcome } from "../types";

/** Plain-language reasons for a branch the daemon kept after an opted-in deletion. */
const KEPT_REASONS: Record<string, string> = {
  get checkout_present() {
    return m.workspace_a_directory_is_back_at_the_worktree_path();
  },
  get root_checkout_branch() {
    return m.workspace_the_main_checkout_has_it_checked_out();
  },
  get default_branch() {
    return m.workspace_it_is_the_default_branch();
  },
  get registration_present() {
    return m.workspace_git_still_registers_the_worktree();
  },
  get checked_out_elsewhere() {
    return m.workspace_another_worktree_has_it_checked_out();
  },
  get not_fully_merged() {
    return m.workspace_it_has_unmerged_commits();
  },
  get delete_failed() {
    return m.workspace_git_refused_the_deletion();
  },
};

/** One sentence reporting what happened to the local branch. */
export function describeBranchOutcome(outcome: WorktreeBranchOutcome): string {
  if (outcome.reason === "delete_failed" && !outcome.name)
    return m.workspace_branch_deletion_failed_the_branch_result_is_unconfirmed();
  if (!outcome.name || outcome.reason === "no_branch")
    return m.workspace_the_worktree_had_no_branch_to_delete();
  const name = outcome.name;
  if (outcome.deleted) return m.workspace_branch_name_deleted({ name });
  if (outcome.reason === "branch_absent") return m.workspace_branch_name_was_already_gone({ name });
  const reason = KEPT_REASONS[outcome.reason ?? ""] ?? m.workspace_git_refused_the_deletion();
  return m.workspace_branch_name_kept_reason({ name, reason });
}
