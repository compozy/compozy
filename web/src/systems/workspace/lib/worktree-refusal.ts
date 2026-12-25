import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/workspace";
import { apiErrorMessage } from "@/lib/api-client";
import { WorktreeApiError } from "../adapters/worktree-api";

/**
 * Canonical daemon error codes (TechSpec §Deterministic error codes). The design
 * artboards quote older hyphenated spellings; these are the ones the runtime
 * actually emits.
 */
export const WORKTREE_ERROR_CODES = {
  nameTaken: "worktree_name_taken",
  pathExists: "worktree_path_exists",
  branchHeld: "branch_held_by_worktree",
  branchAtRoot: "branch_checked_out_at_root",
  baseRefNotFound: "base_ref_not_found",
  repoHasNoCommits: "repo_has_no_commits",
  dirtyRequiresForce: "worktree_dirty_requires_force",
  unpushedRequiresForce: "worktree_unpushed_requires_force",
  sessionActive: "worktree_session_active",
  adoptionMainCheckout: "adoption_main_checkout",
  adoptionForeignRepository: "adoption_foreign_repository",
  adoptionUnreadable: "adoption_unreadable",
  notFound: "worktree_not_found",
  discoveredChanged: "worktree_discovered_changed",
  submodulesRequireConfirmation: "worktree_submodules_require_confirmation",
  checkoutOrphaned: "worktree_checkout_orphaned",
  removalFailed: "worktree_removal_failed",
  safetyCheckFailed: "worktree_safety_check_failed",
} as const;

/** Quantified loss for a removal refusal. Rendered verbatim, never rounded. */
export interface WorktreeRemovalRisk {
  changedFiles: number;
  insertions: number;
  deletions: number;
  unpushedCommits: number;
  /** The commits also live on a remote, so the local loss is recoverable. */
  existsOnRemote: boolean;
  /** Files left in an orphaned checkout; Git cannot tell which hold changes. */
  leftoverFiles: number;
}

export interface WorktreeRefusal {
  code: string;
  message: string;
  /** Present on removal refusals. */
  risk: WorktreeRemovalRisk | null;
  /** Branch also exists on a remote, so the local loss is recoverable. */
  downgrade: boolean;
  /** Named holder for `branch_held_by_worktree`. */
  details: Record<string, string> | null;
}

function readRecord(value: unknown): Record<string, unknown> | null {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null;
}

function readNumber(source: Record<string, unknown> | null, key: string): number {
  const value = source?.[key];
  return typeof value === "number" && Number.isFinite(value) ? value : 0;
}

function readStringDetails(value: unknown): Record<string, string> | null {
  const record = readRecord(value);
  if (!record) return null;
  const details: Record<string, string> = {};
  for (const [key, entry] of Object.entries(record)) {
    if (typeof entry === "string") details[key] = entry;
  }
  return Object.keys(details).length > 0 ? details : null;
}

function readRisk(body: Record<string, unknown>): WorktreeRemovalRisk | null {
  const risk = readRecord(body.risk);
  if (!risk) return null;
  return {
    changedFiles: readNumber(risk, "changed_files"),
    insertions: readNumber(risk, "insertions"),
    deletions: readNumber(risk, "deletions"),
    unpushedCommits: readNumber(risk, "unpushed_commits"),
    existsOnRemote: risk.exists_on_remote === true,
    leftoverFiles: readNumber(risk, "leftover_files"),
  };
}

/** Refusals that name a quantified loss the user may accept with force. */
export function isForceableRemovalRefusal(refusal: WorktreeRefusal | null | undefined): boolean {
  return (
    refusal?.risk != null &&
    (refusal.code === WORKTREE_ERROR_CODES.dirtyRequiresForce ||
      refusal.code === WORKTREE_ERROR_CODES.unpushedRequiresForce ||
      refusal.code === WORKTREE_ERROR_CODES.checkoutOrphaned)
  );
}

/**
 * The single decode point for worktree failures — dialogs consume the result and
 * never re-parse a response body. Returns `null` when the error is not a
 * structured daemon refusal, so callers fall back to the generic message.
 */
export function decodeWorktreeRefusal(
  error: unknown,
  locale: Locale = getLocale()
): WorktreeRefusal | null {
  if (!(error instanceof WorktreeApiError)) return null;

  const body = readRecord(error.body);
  if (!body) return null;
  const code = typeof body.code === "string" ? body.code.trim() : "";
  if (code === "") return null;

  return {
    code,
    message: refusalMessage(code, apiErrorMessage(body) ?? error.message, locale),
    risk: readRisk(body),
    downgrade: body.downgrade === true,
    details: readStringDetails(body.details),
  };
}

/** The branch-held refusal names the worktree already holding the branch. */
export function refusalBranchHolder(refusal: WorktreeRefusal | null): string | null {
  if (refusal?.code !== WORKTREE_ERROR_CODES.branchHeld) return null;
  const holder =
    refusal.details?.worktree_path ?? refusal.details?.worktree ?? refusal.details?.holder;
  return holder?.trim() ? holder : null;
}

function refusalMessage(code: string, fallback: string, locale: Locale = getLocale()): string {
  switch (code) {
    case WORKTREE_ERROR_CODES.nameTaken:
      return m.workspace_a_worktree_with_this_name_already_exists({}, { locale });
    case WORKTREE_ERROR_CODES.pathExists:
      return m.workspace_this_path_is_already_in_use({}, { locale });
    case WORKTREE_ERROR_CODES.branchHeld:
      return m.workspace_this_branch_is_already_checked_out_in_another({}, { locale });
    case WORKTREE_ERROR_CODES.branchAtRoot:
      return m.workspace_this_branch_is_checked_out_in_the_project({}, { locale });
    case WORKTREE_ERROR_CODES.baseRefNotFound:
      return m.workspace_the_base_ref_could_not_be_found({}, { locale });
    case WORKTREE_ERROR_CODES.repoHasNoCommits:
      return m.workspace_create_the_repositorys_first_commit_before_adding_a({}, { locale });
    case WORKTREE_ERROR_CODES.dirtyRequiresForce:
    case WORKTREE_ERROR_CODES.unpushedRequiresForce:
      return m.workspace_removing_this_worktree_would_discard_local_work({}, { locale });
    case WORKTREE_ERROR_CODES.sessionActive:
      return m.workspace_a_session_is_running_a_turn_on_this_worktree({}, { locale });
    case WORKTREE_ERROR_CODES.adoptionMainCheckout:
      return m.workspace_its_metadata_resolves_into_the_main_checkout_not({}, { locale });
    case WORKTREE_ERROR_CODES.adoptionForeignRepository:
      return m.workspace_its_metadata_belongs_to_a_different_repository_nothing({}, { locale });
    case WORKTREE_ERROR_CODES.adoptionUnreadable:
      return m.workspace_its_linked_worktree_metadata_could_not_be_verified({}, { locale });
    case WORKTREE_ERROR_CODES.submodulesRequireConfirmation:
      return m.workspace_confirm_populated_submodules({}, { locale });
    case WORKTREE_ERROR_CODES.checkoutOrphaned:
      return m.workspace_its_git_metadata_git_is_missing_so_this({}, { locale });
    case WORKTREE_ERROR_CODES.removalFailed:
      return m.workspace_git_could_not_remove_this_worktree_the_daemon({}, { locale });
    case WORKTREE_ERROR_CODES.safetyCheckFailed:
      return m.workspace_compozyos_could_not_check_this_worktree_for_unsaved({}, { locale });
    default:
      return fallback;
  }
}
