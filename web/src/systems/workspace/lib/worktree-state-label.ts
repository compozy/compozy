import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/workspace";
import type { WorktreeDisplayState } from "../types";

export type WorktreeChipState = Exclude<WorktreeDisplayState, "ready">;

/**
 * `error` is a status read failure — it blocks dependent actions and does not
 * mean "dirty". `failed` is the distinct lifecycle state of a creation that
 * rolled back (TechSpec N-004); the two are never merged.
 */
const CHIP_LABEL = {
  pending: m.workspace_worktree_state_pending,
  discovered: m.workspace_worktree_state_discovered,
  missing: m.workspace_worktree_state_missing,
  error: m.workspace_worktree_state_error,
  failed: m.workspace_worktree_state_failed,
};

export function worktreeStateLabel(state: WorktreeChipState, locale: Locale) {
  return CHIP_LABEL[state]({}, { locale });
}
