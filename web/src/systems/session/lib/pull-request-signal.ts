import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
/**
 * Pure mapping from a session's PR facts to what the chip and the board card draw.
 *
 * Signal grammar (board §S1 Decisions): the PR shape stays neutral because
 * open/draft/merged/closed is taxonomy, and color appears only where the PR asks
 * for a decision (failing, changes requested, conflicts) or is ready. Facts that
 * are stale or unknown never assemble into "Ready to merge" (Business Rule 9).
 */
import type { PillTone } from "@compozy/ui";

import { formatMessageTimestamp } from "./format-timestamp";
import { middleTruncate } from "./middle-truncate";
import type {
  SessionPullRequest,
  SessionPullRequestFacts,
  SessionPullRequestLookup,
} from "./session-pull-request";

export type PullRequestShape = "open" | "draft" | "merged" | "closed";

export const PULL_REQUEST_SHAPE_WORD = (locale: Locale): Record<PullRequestShape, string> => ({
  get open() {
    return m.session_status_open({}, { locale });
  },
  get draft() {
    return m.session_status_draft({}, { locale });
  },
  get merged() {
    return m.session_status_merged({}, { locale });
  },
  get closed() {
    return m.session_status_closed({}, { locale });
  },
});

/** Branch label width in the chip, keeping the tail; the full name rides the tooltip. */
export const PULL_REQUEST_BRANCH_MAX_CHARS = 32;
const PULL_REQUEST_BRANCH_TAIL_CHARS = 12;

export function pullRequestShape(
  pr: Pick<SessionPullRequest, "state" | "draft">
): PullRequestShape {
  return pr.state === "open" && pr.draft === true ? "draft" : pr.state;
}

/** The facts are current: the last lookup succeeded and the entry is not stale. */
export function pullRequestFactsFresh(
  lookup: SessionPullRequestLookup | null | undefined
): boolean {
  return lookup?.state === "ok" && !lookup.stale;
}

/** Ready only when the daemon says so and every fact behind it is fresh. */
export function pullRequestIsReady(
  pr: SessionPullRequest,
  lookup: SessionPullRequestLookup | null | undefined
): boolean {
  return (
    pr.ready_to_merge && pr.state === "open" && pr.draft === false && pullRequestFactsFresh(lookup)
  );
}

export interface PullRequestSignalPart {
  id: "ready" | "checks" | "review";
  label: string;
  /** `null` reads in muted ink; a tone marks a decision or readiness. */
  tone: PillTone | null;
  /** Leading mark: a tone dot, the pending spinner, the passing check, or nothing. */
  mark: "dot" | "spinner" | "check" | "none";
}

function checksSignal(pr: SessionPullRequest, locale: Locale): PullRequestSignalPart {
  const { checks } = pr;
  switch (checks.state) {
    case "failing":
      return {
        id: "checks",
        label: m.session_status_failed_failing({ failed: checks.failed }, { locale }),
        tone: "destructive",
        mark: "dot",
      };
    case "pending":
      return {
        id: "checks",
        label: m.session_status_pending_pending({ pending: checks.pending }, { locale }),
        tone: null,
        mark: "spinner",
      };
    case "passing":
      return {
        id: "checks",
        label: m.session_status_passed_passed({ passed: checks.passed }, { locale }),
        tone: null,
        mark: "check",
      };
    case "none":
      return {
        id: "checks",
        label: m.session_status_no_checks({}, { locale }),
        tone: null,
        mark: "none",
      };
    default:
      return {
        id: "checks",
        label: m.session_status_checks_unknown({}, { locale }),
        tone: null,
        mark: "none",
      };
  }
}

function reviewSignal(pr: SessionPullRequest, locale: Locale): PullRequestSignalPart | null {
  if (pr.review_decision === "changes_requested") {
    return {
      id: "review",
      label: m.session_status_changes_requested({}, { locale }),
      tone: "destructive",
      mark: "dot",
    };
  }
  if (pr.mergeable === "conflicting") {
    return {
      id: "review",
      label: m.session_status_conflicts({}, { locale }),
      tone: "destructive",
      mark: "dot",
    };
  }
  if (pr.review_decision === "approved") {
    return {
      id: "review",
      label: m.session_status_approved({}, { locale }),
      tone: null,
      mark: "none",
    };
  }
  if (pr.review_decision === "review_required") {
    return {
      id: "review",
      label: m.session_status_review_required({}, { locale }),
      tone: null,
      mark: "none",
    };
  }
  return null;
}

/**
 * At most two signals for an open PR; terminal PRs carry none because the shape
 * alone tells merged from closed. Stale facts keep their words in muted ink.
 */
export function pullRequestChipSignals(
  pr: SessionPullRequest,
  lookup: SessionPullRequestLookup | null | undefined,
  locale: Locale
): PullRequestSignalPart[] {
  if (pr.state !== "open") return [];
  if (pullRequestIsReady(pr, lookup)) {
    return [
      {
        id: "ready",
        label: m.session_status_ready_to_merge({}, { locale }),
        tone: "success",
        mark: "dot",
      },
    ];
  }
  const signals = [checksSignal(pr, locale), reviewSignal(pr, locale)].filter(
    (part): part is PullRequestSignalPart => part !== null
  );
  return pullRequestFactsFresh(lookup) ? signals : signals.map(part => ({ ...part, tone: null }));
}

const LOOKUP_CAUSE_TEXT = (locale: Locale): Record<string, string> =>
  ({
    get credential_absent() {
      return m.session_status_git_hub_not_connected({}, { locale });
    },
    get unsupported_remote() {
      return m.session_status_this_remote_isnt_on_a_supported_forge({}, { locale });
    },
    get rate_limited() {
      return m.session_status_rate_limited_by_git_hub({}, { locale });
    },
    get credential_expired() {
      return m.session_status_github_login_expired({}, { locale });
    },
    get access_denied() {
      return m.session_status_github_access_denied({}, { locale });
    },
    get sso_required() {
      return m.session_status_github_sso_required({}, { locale });
    },
    get repository_not_found() {
      return m.session_status_github_repository_not_found({}, { locale });
    },
    get provider_failed() {
      return m.session_status_lookup_failed_retry({}, { locale });
    },
    get provider_disabled() {
      return m.session_status_the_forge_provider_is_turned_off({}, { locale });
    },
    get pr_identity_changed() {
      return m.session_status_this_branch_now_belongs_to_a_different_pr({}, { locale });
    },
    get repository_changed() {
      return m.session_status_this_project_now_points_at_another_repository({}, { locale });
    },
  }) satisfies Record<Exclude<SessionPullRequestLookup["cause"], "">, string>;

/**
 * Plain words for a sanitized lookup cause; an unrecognized cause stays generic. A rate limit
 * names the time lookups resume when the daemon knows it.
 */
export function pullRequestCauseText(
  cause: string | null | undefined,
  retryAfter?: string | null,
  locale: Locale = getLocale()
): string {
  const text =
    (cause &&
      Object.hasOwn(LOOKUP_CAUSE_TEXT(locale), cause) &&
      LOOKUP_CAUSE_TEXT(locale)[cause]) ||
    m.session_status_couldnt_look_up_the_pull_request({}, { locale });
  const resumesAt = retryAfter ? Date.parse(retryAfter) : Number.NaN;
  // A reset already past says nothing useful until the next lookup replaces the cached error.
  if (cause !== "rate_limited" || !Number.isFinite(resumesAt) || resumesAt <= Date.now()) {
    return text;
  }
  return m.session_status_text_until_detail1(
    { text, detail1: formatMessageTimestamp(resumesAt, locale) },
    { locale }
  );
}

/** One line of the details: a plain sentence and a mark, in the signal grammar of the chip. */
export interface PullRequestDetailLine {
  id: "checks" | "review" | "merge";
  text: string;
  /** `null` reads in muted ink; a tone marks a decision. */
  tone: PillTone | null;
  mark: PullRequestSignalPart["mark"];
  /** The last lookup failed, so this is the last fact we have rather than a current one. */
  stale?: boolean;
}

function checksDetail({ checks }: SessionPullRequest, locale: Locale): PullRequestDetailLine {
  const total = checks.passed + checks.failed + checks.pending;
  const line = { id: "checks" as const, tone: null };
  switch (checks.state) {
    case "failing":
      return {
        ...line,
        text: m.session_status_failed_of_total_checks_failing(
          { failed: checks.failed, total },
          { locale }
        ),
        tone: "destructive",
        mark: "dot",
      };
    case "pending":
      return {
        ...line,
        text: m.session_status_pending_of_total_checks_pending(
          { pending: checks.pending, total },
          { locale }
        ),
        mark: "spinner",
      };
    case "passing":
      return {
        ...line,
        text:
          checks.passed === 1
            ? m.session_status_one_check_passed({}, { locale })
            : m.session_status_all_passed_checks_passed({ passed: checks.passed }, { locale }),
        mark: "check",
      };
    case "none":
      return { ...line, text: m.session_status_no_checks({}, { locale }), mark: "dot" };
    default:
      return { ...line, text: m.session_status_checks_unknown({}, { locale }), mark: "dot" };
  }
}

function reviewDetail(pr: SessionPullRequest, locale: Locale): PullRequestDetailLine {
  const line = { id: "review" as const, tone: null };
  switch (pr.review_decision) {
    case "approved":
      return { ...line, text: m.session_status_approved({}, { locale }), mark: "check" };
    case "changes_requested":
      return {
        ...line,
        text: m.session_status_changes_requested({}, { locale }),
        tone: "destructive",
        mark: "dot",
      };
    case "review_required":
      return { ...line, text: m.session_status_review_required({}, { locale }), mark: "dot" };
    case "none":
      return { ...line, text: m.session_status_no_review_needed({}, { locale }), mark: "check" };
    default:
      return { ...line, text: m.session_status_review_unknown({}, { locale }), mark: "dot" };
  }
}

function mergeDetail(pr: SessionPullRequest, locale: Locale): PullRequestDetailLine {
  const line = { id: "merge" as const, tone: null };
  if (pr.mergeable === "conflicting") {
    return {
      ...line,
      text: m.session_status_conflicts({}, { locale }),
      tone: "destructive",
      mark: "dot",
    };
  }
  return pr.mergeable === "mergeable"
    ? { ...line, text: m.session_status_no_conflicts({}, { locale }), mark: "check" }
    : { ...line, text: m.session_status_conflicts_unknown({}, { locale }), mark: "dot" };
}

/** Stale facts keep their words in muted ink, as the chip's own signals do. */
function pullRequestDetailLines(
  pr: SessionPullRequest,
  fresh: boolean,
  locale: Locale
): PullRequestDetailLine[] {
  const lines = [checksDetail(pr, locale), reviewDetail(pr, locale), mergeDetail(pr, locale)];
  return fresh ? lines : lines.map(line => ({ ...line, tone: null, stale: true }));
}

export type PullRequestChipModel =
  | {
      kind: "branch";
      branch: string;
      branchLabel: string;
      /** Lookup marker: still looking, unavailable, or no confirmed match. */
      marker: "pending" | "unavailable" | "incomplete" | null;
      /** Tooltip body under the branch name. */
      detail: string;
      ariaLabel: string;
    }
  | {
      kind: "pull-request";
      branch: string;
      number: number;
      url: string;
      shape: PullRequestShape;
      word: string;
      signals: PullRequestSignalPart[];
      stale: boolean;
      /** What stands between an open PR and merging; terminal PRs have none. */
      lines: PullRequestDetailLine[];
      failedNames: string[];
      /** Failing checks past the named ones. */
      failedMore: number;
      /** Sanitized cause of the last failed lookup, shown beside "last checked". */
      causeText: string | null;
      observedAt: string | null;
      ariaLabel: string;
    };

function branchDetail(
  lookup: SessionPullRequestLookup | null | undefined,
  locale: Locale
): {
  marker: "pending" | "unavailable" | "incomplete" | null;
  detail: string;
} {
  switch (lookup?.state) {
    case "pending":
      return {
        marker: "pending",
        detail: m.session_status_looking_up_a_pull_request_for_this_branch({}, { locale }),
      };
    case "error":
      return {
        marker: "unavailable",
        detail: pullRequestCauseText(lookup.cause, lookup.retry_after, locale),
      };
    case "incomplete":
      return {
        marker: "incomplete",
        detail: m.session_status_couldnt_match_a_pr_for_this_branch({}, { locale }),
      };
    default:
      return {
        marker: null,
        detail: m.session_status_no_pull_request_for_this_branch_yet({}, { locale }),
      };
  }
}

/** The chip for a session's facts, or `null` when the session has no branch. */
export function pullRequestChipModel(
  facts: SessionPullRequestFacts,
  locale: Locale = getLocale()
): PullRequestChipModel | null {
  const branch = facts.branch?.trim() ?? "";
  const lookup = facts.pull_request_lookup;
  if (branch === "" || !lookup) return null;
  const pr = facts.pull_request;
  if (!pr) {
    return {
      kind: "branch",
      branch,
      branchLabel: middleTruncate(
        branch,
        PULL_REQUEST_BRANCH_MAX_CHARS,
        PULL_REQUEST_BRANCH_TAIL_CHARS
      ),
      ...branchDetail(lookup, locale),
      ariaLabel: m.session_status_branch_branch({ branch }, { locale }),
    };
  }
  const shape = pullRequestShape(pr);
  const word = PULL_REQUEST_SHAPE_WORD(locale)[shape];
  const failedNames = pr.checks.state === "failing" ? pr.checks.failed_names.slice(0, 5) : [];
  return {
    kind: "pull-request",
    branch,
    number: pr.number,
    url: pr.url,
    shape,
    word,
    signals: pullRequestChipSignals(pr, lookup, locale),
    stale: lookup.stale || lookup.state === "error",
    lines:
      pr.state === "open" ? pullRequestDetailLines(pr, pullRequestFactsFresh(lookup), locale) : [],
    failedNames,
    failedMore: failedNames.length > 0 ? Math.max(pr.checks.failed - failedNames.length, 0) : 0,
    causeText:
      lookup.state === "error"
        ? pullRequestCauseText(lookup.cause, lookup.retry_after, locale)
        : null,
    observedAt: lookup.observed_at,
    ariaLabel: m.session_status_pull_request_number_word({ number: pr.number, word }, { locale }),
  };
}

export interface PullRequestPill {
  label: string;
  tone: PillTone;
}

/**
 * The one status a board card shows for its PR: failing › changes › conflicts
 * › ready › draft, and the terminal shapes. An open PR with nothing to say has
 * no pill.
 */
export function pullRequestPill(
  pr: SessionPullRequest | null | undefined,
  lookup: SessionPullRequestLookup | null | undefined,
  locale: Locale = getLocale()
): PullRequestPill | null {
  if (!pr) return null;
  if (pr.state === "merged")
    return { label: m.session_status_merged({}, { locale }), tone: "info" };
  if (pr.state === "closed")
    return { label: m.session_status_closed({}, { locale }), tone: "neutral" };
  if (pr.checks.state === "failing")
    return { label: m.session_status_checks_failing({}, { locale }), tone: "destructive" };
  if (pr.review_decision === "changes_requested") {
    return { label: m.session_status_changes_requested({}, { locale }), tone: "destructive" };
  }
  if (pr.mergeable === "conflicting")
    return { label: m.session_status_conflicts({}, { locale }), tone: "destructive" };
  if (pullRequestIsReady(pr, lookup))
    return { label: m.session_status_ready_to_merge({}, { locale }), tone: "success" };
  if (pr.draft === true) return { label: m.session_status_draft({}, { locale }), tone: "neutral" };
  return null;
}
