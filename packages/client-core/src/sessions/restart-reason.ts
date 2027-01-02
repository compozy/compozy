/** The public reasons of `restart.reason`. The daemon maps its internal causes to them. */
const RESTART_REASONS = [
  "interruption_too_old",
  "operator_stop",
  "crash_loop",
  "attempt_limit",
  "disabled",
  "archived",
  "permissions_changed",
  "directory_missing",
  "worktree_missing",
  "provider_unavailable",
  "question_expired",
  "continuation_failed",
] as const;

export type RestartReason = (typeof RESTART_REASONS)[number] | "unknown";

/** A newer daemon can send a reason that this build does not know. It gets the general text. */
export function restartReason(reason: string | null | undefined): RestartReason {
  return RESTART_REASONS.find(known => known === reason) ?? "unknown";
}
