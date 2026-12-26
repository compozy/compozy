import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/extension_native";
import * as workspace from "@compozy/i18n/messages/workspace";

import type {
  WorktreeExitAction,
  WorktreeExitCleanupEvidence,
  WorktreeExitCommitScope,
  WorktreeExitPlanPayload,
  WorktreeForgeCapabilities,
} from "../types";

/** Exit plans identify the forge by provider. Leave other providers' action labels intact. */
export function forgeActionLabel(
  provider: string | undefined,
  action: string,
  label: string,
  locale: Locale
): string {
  if (provider !== "github") return label;
  if (action === "open_pr") return m.extension_native_forge_github_open_pr({}, { locale });
  if (action === "view_pr") return m.extension_native_forge_github_view_pr({}, { locale });
  return label;
}

/**
 * Actions that open a dialog before anything runs. Purely a UI routing fact —
 * whether the action is *allowed* is the daemon's call and lives in `enabled`.
 */
const ACTIONS_REQUIRING_INPUT = new Set<string>(["commit", "commit_push", "open_pr"]);
/** Actions whose whole effect is navigating to an already-existing URL. */
const ACTIONS_OPENING_URL = new Set<string>(["view_pr"]);

export interface WorktreeExitLadderRow {
  action: WorktreeExitAction;
  /** Provider vocabulary from the plan. Never a web-side default. */
  label: string;
  enabled: boolean;
  /** Localized reason for the menu row and disabled title. */
  blockedReason?: string;
  publish: boolean;
  url?: string;
  prNumber?: number;
  isPrimary: boolean;
  requiresInput: boolean;
  opensURL: boolean;
}

export interface WorktreeExitLadder {
  worktreeID: string;
  rows: WorktreeExitLadderRow[];
  /** The daemon's computed primary; falls back to the first row so the control always names itself. */
  primary?: WorktreeExitLadderRow;
  menuRows: WorktreeExitLadderRow[];
  /** True when one cause blocks every action (status unreadable, bound session running). */
  blocked: boolean;
  /** Reason for the block in the selected language. */
  blockedReason?: string;
  base?: string;
  browserURL?: string;
  commitScope: WorktreeExitCommitScope;
  cleanup: WorktreeExitCleanupEvidence;
  /** Absent ⇒ no forge serves this remote; PR affordances are absent, never disabled. */
  forge?: WorktreeForgeCapabilities;
  forgeStatus?: NonNullable<WorktreeExitPlanPayload["forge_status"]>;
  /** True when the plan carries an open/merged request record from the provider. */
  hasForgeStatus: boolean;
}

/** Preserve unknown messages and provider diagnostics. */
export function worktreeExitReason(reason: string | undefined, locale: Locale): string | undefined {
  switch (reason) {
    case "Switch to the registered worktree branch before continuing.":
      return workspace.workspace_worktree_branch_mismatch({}, { locale });
    case "Cannot compare branches. Fetch the pull request base and try again.":
      return workspace.workspace_worktree_base_unavailable({}, { locale });
    case "HEAD changed during the push. Check the remote branch.":
      return workspace.workspace_worktree_push_head_changed({}, { locale });
    case "Set one push URL for origin that points to the planned repository fork.":
      return workspace.workspace_worktree_fork_destination({}, { locale });
    case "Git did not confirm the push destination. Check the branch in the repository fork.":
      return workspace.workspace_worktree_fork_receipt({}, { locale });
    default:
      return reason;
  }
}

function toRow(
  row: WorktreeExitPlanPayload["actions"][number],
  primary: string | undefined,
  locale: Locale
): WorktreeExitLadderRow {
  return {
    action: row.action,
    label: row.label,
    enabled: row.enabled,
    blockedReason: worktreeExitReason(row.blocked_reason, locale),
    publish: row.publish ?? false,
    url: row.url,
    prNumber: row.pr_number,
    isPrimary: primary !== undefined && row.action === primary,
    requiresInput: ACTIONS_REQUIRING_INPUT.has(row.action),
    opensURL: ACTIONS_OPENING_URL.has(row.action),
  };
}

/**
 * Projects the daemon's exit plan into the split-button view model.
 *
 * Preserve row order, action labels and enablement from the daemon.
 * Localize recognized reasons and select the first visible control.
 */
export function toWorktreeExitLadder(
  plan: WorktreeExitPlanPayload,
  locale: Locale = getLocale()
): WorktreeExitLadder {
  const rows = plan.actions.map(row => toRow(row, plan.primary, locale));
  const primary = rows.find(row => row.isPrimary) ?? rows[0];
  const blockedReason = worktreeExitReason(plan.global_pause_cause?.trim(), locale);
  return {
    worktreeID: plan.worktree_id,
    rows,
    primary,
    menuRows: primary ? rows.filter(row => row.action !== primary.action) : rows,
    blocked: Boolean(blockedReason),
    blockedReason: blockedReason === "" ? undefined : blockedReason,
    base: plan.base,
    browserURL: plan.browser_url,
    commitScope: plan.commit_scope,
    cleanup: plan.cleanup,
    forge: plan.forge ?? undefined,
    forgeStatus: plan.forge_status ?? undefined,
    hasForgeStatus: Boolean(plan.forge_status),
  };
}

/**
 * Porcelain dirty total from the daemon. Untracked names are listed separately;
 * they are already counted in `changed_files`.
 */
export function commitScopeTotal(scope: WorktreeExitCommitScope): number {
  return scope.changed_files;
}

export function isCommitScopeEmpty(scope: WorktreeExitCommitScope): boolean {
  return commitScopeTotal(scope) === 0;
}
