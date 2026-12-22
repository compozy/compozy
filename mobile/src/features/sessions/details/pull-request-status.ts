import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_details";

import type { SessionSummary } from "@/data/sessions";

type PullRequest = NonNullable<SessionSummary["pull_request"]>;
type Lookup = SessionSummary["pull_request_lookup"];

export interface PullRequestStatus {
  label: string;
  /** A color only where the pull request asks for a decision or is ready, as on the desktop. */
  tone: "muted" | "destructive" | "success";
}

/** The last lookup succeeded, and nothing says that its facts are old. */
function isFresh(lookup: Lookup | undefined): boolean {
  return lookup?.state === "ok" && !lookup.stale;
}

function checksStatus({ checks }: PullRequest, locale: Locale): PullRequestStatus {
  const total = checks.passed + checks.failed + checks.pending;
  switch (checks.state) {
    case "failing":
      return {
        label: m.mobile_details_checks_failing({ failed: checks.failed, total }, { locale }),
        tone: "destructive",
      };
    case "pending":
      return {
        label: m.mobile_details_checks_pending({ pending: checks.pending, total }, { locale }),
        tone: "muted",
      };
    case "passing":
      return { label: m.mobile_details_checks_pass({}, { locale }), tone: "muted" };
    case "none":
      return { label: m.mobile_details_no_checks({}, { locale }), tone: "muted" };
    default:
      return { label: m.mobile_details_checks_unknown({}, { locale }), tone: "muted" };
  }
}

function currentStatus(pr: PullRequest, fresh: boolean, locale: Locale): PullRequestStatus {
  if (pr.state === "merged") {
    return { label: m.mobile_details_merged({}, { locale }), tone: "muted" };
  }
  if (pr.state === "closed") {
    return { label: m.mobile_details_closed({}, { locale }), tone: "muted" };
  }
  if (pr.checks.state === "failing") return checksStatus(pr, locale);
  if (pr.review_decision === "changes_requested") {
    return { label: m.mobile_details_changes_requested({}, { locale }), tone: "destructive" };
  }
  if (pr.mergeable === "conflicting") {
    return { label: m.mobile_details_conflicts({}, { locale }), tone: "destructive" };
  }
  if (pr.ready_to_merge && pr.draft === false && fresh) {
    return { label: m.mobile_details_ready_to_merge({}, { locale }), tone: "success" };
  }
  if (pr.draft) return { label: m.mobile_details_draft({}, { locale }), tone: "muted" };
  return checksStatus(pr, locale);
}

/**
 * The one fact that matters most about a pull request, in the desktop order
 * (`web/src/systems/session/lib/pull-request-signal.ts`). Old facts keep their words without a
 * color, and they never read "Ready to merge".
 */
export function pullRequestStatus(
  pr: PullRequest,
  lookup: Lookup | undefined,
  locale: Locale
): PullRequestStatus {
  const fresh = isFresh(lookup);
  const status = currentStatus(pr, fresh, locale);
  return fresh ? status : { ...status, tone: "muted" };
}
