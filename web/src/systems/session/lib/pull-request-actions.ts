import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
/**
 * The PR chip menu (`_uiux.md` S2, Business Rules 14–15): one primary next
 * action, then Open PR and Refresh, then whichever agent prompts remain.
 * Unavailable actions are absent, never disabled.
 */
import type { SessionPullRequest } from "./session-pull-request";

/** Exit-plan actions the chip may lead with; `view_pr` is Open PR's job. */
const CHIP_EXIT_ACTIONS = new Set(["commit_push", "push", "open_pr"]);

export interface PullRequestExitCandidate {
  action: string;
  /** Provider vocabulary from the plan, rendered verbatim. */
  label: string;
  enabled: boolean;
  blockedReason?: string;
}

export interface PullRequestExitPlanView {
  primary?: PullRequestExitCandidate;
  rows?: readonly PullRequestExitCandidate[];
  /** One cause blocks every exit action (status unreadable, bound session running). */
  blocked: boolean;
  blockedReason?: string;
}

export type PullRequestMenuItem =
  | { id: "exit"; label: string; action: string }
  | { id: "fix"; label: string }
  | { id: "address"; label: string }
  | { id: "open"; label: string; url: string }
  | { id: "refresh"; label: string };

export interface PullRequestMenuModel {
  primary: PullRequestMenuItem | null;
  /** The exit plan's reason when it blocked its own action; the primary item's tooltip. */
  primaryReason?: string;
  rest: PullRequestMenuItem[];
  prompts: PullRequestMenuItem[];
}

export interface PullRequestMenuInput {
  pullRequest: SessionPullRequest | null | undefined;
  /** User-controllable sessions get exit actions and agent prompts. */
  controllable: boolean;
  /** The bound managed worktree's exit plan; absent for workspace-root sessions. */
  exitPlan?: PullRequestExitPlanView;
}

function exitItem(input: PullRequestMenuInput): {
  item: PullRequestMenuItem | null;
  reason?: string;
} {
  const plan = input.exitPlan;
  const primary =
    plan?.primary?.action === "commit"
      ? plan.rows?.find(row => row.action === "commit_push" && row.enabled)
      : plan?.primary;
  if (!input.controllable || !plan || !primary || !CHIP_EXIT_ACTIONS.has(primary.action)) {
    return { item: null };
  }
  if (plan.blocked) return { item: null, reason: plan.blockedReason };
  if (!primary.enabled) return { item: null, reason: primary.blockedReason };
  return { item: { id: "exit", label: primary.label, action: primary.action } };
}

export function pullRequestMenuModel(
  input: PullRequestMenuInput,
  locale: Locale = getLocale()
): PullRequestMenuModel {
  const pr = input.pullRequest;
  const open = pr?.state === "open";
  const canFix = input.controllable && open && pr.checks.state === "failing";
  const canAddress = input.controllable && open && pr.review_decision === "changes_requested";
  const openItem: PullRequestMenuItem | null = pr?.url
    ? { id: "open", label: m.session_status_open_pr({}, { locale }), url: pr.url }
    : null;
  const fix: PullRequestMenuItem = {
    id: "fix",
    label: m.session_status_fix_failing_checks({}, { locale }),
  };
  const address: PullRequestMenuItem = {
    id: "address",
    label: m.session_status_address_review_comments({}, { locale }),
  };

  const exit = exitItem(input);
  const primary = exit.item ?? (canFix ? fix : canAddress ? address : openItem);
  const rest: PullRequestMenuItem[] = [];
  if (openItem && primary !== openItem) rest.push(openItem);
  rest.push({ id: "refresh", label: m.session_status_refresh({}, { locale }) });
  const prompts: PullRequestMenuItem[] = [];
  if (canFix && primary !== fix) prompts.push(fix);
  if (canAddress && primary !== address) prompts.push(address);

  return {
    primary,
    ...(exit.reason ? { primaryReason: exit.reason } : {}),
    rest,
    prompts,
  };
}

const MAX_FAILED_NAMES = 5;

/** One normal user prompt asking this session's agent to fix the failing checks. */
export function buildFixChecksPrompt(pr: SessionPullRequest, locale: Locale = getLocale()): string {
  const names = pr.checks.failed_names.slice(0, MAX_FAILED_NAMES);
  const summary = [
    m.session_status_checks_failing_prompt(
      { number: pr.number, url: pr.url, head: pr.head_sha },
      { locale }
    ),
    ...(names.length > 0
      ? [m.session_status_failing_checks_prompt({ names: names.join(", ") }, { locale })]
      : []),
  ].join(" ");
  return [summary, m.session_status_fix_each_failure_prompt({}, { locale })].join("\n\n");
}

/** One normal user prompt asking this session's agent to address the requested changes. */
export function buildAddressReviewPrompt(
  pr: SessionPullRequest,
  locale: Locale = getLocale()
): string {
  return [
    m.session_status_changes_requested_prompt(
      { number: pr.number, url: pr.url, head: pr.head_sha },
      { locale }
    ),
    m.session_status_address_each_comment_prompt({}, { locale }),
  ].join("\n\n");
}
