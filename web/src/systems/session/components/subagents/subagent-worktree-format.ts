import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_subagents";
// Worktree facts of an isolated subagent (`_uiux.md` S5, DESIGN-NOTES §Geometry,
// §Signal, §Copy, Gap 8). Truthful UI: a fact the daemon has not observed is
// absent, never zero; "PR status unknown" is never "No pull request".

import {
  GitMerge,
  GitPullRequest,
  GitPullRequestClosed,
  GitPullRequestDraft,
  type LucideIcon,
} from "@compozy/ui/icons";

import { middleTruncate as truncateMiddle } from "../../lib/middle-truncate";
import type {
  SubagentPullRequestState,
  SubagentPullRequestView,
  SubagentView,
  SubagentWorktreeView,
} from "./types";

/** Card and roster branch width: ~26 ch, middle-truncated to keep the hash suffix. */
export const SUBAGENT_BRANCH_MAX_CHARS = 26;
const BRANCH_TAIL_CHARS = 8;
const SHORT_SHA_CHARS = 7;

/** Middle-truncates a subagent branch to the card and roster width, keeping the hash suffix. */
export function middleTruncate(
  value: string,
  max = SUBAGENT_BRANCH_MAX_CHARS,
  tail = BRANCH_TAIL_CHARS
): string {
  return truncateMiddle(value, max, tail);
}

/** The facts to draw, or `null` for a shared subagent (no facts, unchanged UI). */
export function subagentWorktree(subagent: SubagentView): SubagentWorktreeView | null {
  return subagent.isolation === "worktree" ? (subagent.worktree ?? null) : null;
}

/** The PR the card and roster link to; `null` for none, unknown and not yet observed. */
export function subagentPullRequest(subagent: SubagentView): SubagentPullRequestView | null {
  return subagentWorktree(subagent)?.pull_request ?? null;
}

export function subagentPullRequestLabel(pr: SubagentPullRequestView): string {
  return `#${pr.number}`;
}

export function subagentPullRequestAriaLabel(
  pr: SubagentPullRequestView,
  locale: Locale = getLocale()
): string {
  return m.session_subagents_pull_request_number_state(
    { number: pr.number, state: pr.state },
    { locale }
  );
}

export const getSubagentPrUnknown = m.session_subagents_pr_status_unknown;
export const getSubagentPrNone = m.session_subagents_no_pull_request;

export type SubagentWorktreeFact =
  | { label: string; kind: "mono"; value: string }
  | { label: string; kind: "base"; ref: string; sha: string | null }
  | {
      label: string;
      kind: "commits";
      ahead: string | null;
      changes: { text: string; dirty: boolean } | null;
    }
  | { label: string; kind: "pull-request"; pr: SubagentPullRequestView }
  | { label: string; kind: "pull-request-note"; text: string }
  | { label: string; kind: "observed"; iso: string };

const SHA = /^[0-9a-f]{7,40}$/i;
const shortSha = (sha: string) => sha.slice(0, SHORT_SHA_CHARS);

/**
 * Gap 8: the requested ref with the short creation sha when they differ
 * (`origin/main · 4be1c9d`); the short sha alone when no ref was requested
 * (the daemon then records the parent's HEAD sha as `base_ref`).
 */
function baseFact(
  worktree: SubagentWorktreeView,
  locale: Locale = getLocale()
): SubagentWorktreeFact {
  const ref = worktree.base_ref.trim();
  const sha = worktree.base_sha;
  const refIsSha = SHA.test(ref) && (sha === null || sha.startsWith(ref));
  if (refIsSha)
    return {
      label: m.session_subagents_base({}, { locale }),
      kind: "base",
      ref: shortSha(ref),
      sha: null,
    };
  return {
    label: m.session_subagents_base({}, { locale }),
    kind: "base",
    ref,
    sha: sha === null ? null : shortSha(sha),
  };
}

function commitsFact(
  worktree: SubagentWorktreeView,
  locale: Locale = getLocale()
): SubagentWorktreeFact | null {
  const { commits_ahead: ahead, dirty_files: dirty } = worktree;
  if (ahead === null && dirty === null) return null;
  return {
    label: m.session_subagents_commits({}, { locale }),
    kind: "commits",
    ahead: ahead === null ? null : m.session_subagents_ahead_ahead({ ahead }, { locale }),
    changes:
      dirty === null
        ? null
        : dirty === 0
          ? { text: m.session_subagents_clean({}, { locale }), dirty: false }
          : { text: m.session_subagents_dirty_changed({ dirty }, { locale }), dirty: true },
  };
}

function pullRequestFact(
  worktree: SubagentWorktreeView,
  locale: Locale = getLocale()
): SubagentWorktreeFact | null {
  switch (worktree.pull_request_status) {
    case null:
      return null;
    case "unknown":
      return {
        label: m.session_subagents_pr({}, { locale }),
        kind: "pull-request-note",
        text: getSubagentPrUnknown(),
      };
    case "none":
      return {
        label: m.session_subagents_pr({}, { locale }),
        kind: "pull-request-note",
        text: getSubagentPrNone(),
      };
    default:
      return worktree.pull_request
        ? {
            label: m.session_subagents_pr({}, { locale }),
            kind: "pull-request",
            pr: worktree.pull_request,
          }
        : {
            label: m.session_subagents_pr({}, { locale }),
            kind: "pull-request-note",
            text: getSubagentPrUnknown(),
          };
  }
}

/**
 * Hover fact rows in board order: Worktree · Branch · Base, then the settle
 * snapshot (Commits · PR · Observed) only for what was actually observed.
 */
export function subagentWorktreeFacts(
  worktree: SubagentWorktreeView,
  locale: Locale = getLocale()
): SubagentWorktreeFact[] {
  const facts: (SubagentWorktreeFact | null)[] = [
    { label: m.session_subagents_worktree({}, { locale }), kind: "mono", value: worktree.name },
    { label: m.session_subagents_branch({}, { locale }), kind: "mono", value: worktree.branch },
    baseFact(worktree, locale),
    commitsFact(worktree, locale),
    pullRequestFact(worktree, locale),
    worktree.observed_at === null
      ? null
      : {
          label: m.session_subagents_observed({}, { locale }),
          kind: "observed",
          iso: worktree.observed_at,
        },
  ];
  return facts.filter((fact): fact is SubagentWorktreeFact => fact !== null);
}

/** PR glyph tone (DESIGN-NOTES §Signal): open info · draft faint · merged success · closed faint. */
export const SUBAGENT_PR_TONE: Record<SubagentPullRequestState, string> = {
  open: "text-info",
  draft: "text-faint",
  merged: "text-success",
  closed: "text-faint",
};

/** Gap 1: lucide git marks, so PR state never borrows the subagent's own status glyphs. */
export const SUBAGENT_PR_GLYPH: Record<SubagentPullRequestState, LucideIcon> = {
  open: GitPullRequest,
  draft: GitPullRequestDraft,
  merged: GitMerge,
  closed: GitPullRequestClosed,
};
