import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
/**
 * How a session's linked work groups and summarizes. The daemon owns every fact here, its order
 * included; the list route returns the full set, so grouping is presentation over one complete
 * response and keeps the order it was given.
 */
import type { components } from "@compozy/client";
import { foldSearchText, searchTextIncludes } from "@compozy/ui";

import type { SessionPayload } from "../types";

import { repositoryForgeName } from "./session-link-input";
import {
  pullRequestChipModel,
  pullRequestPill,
  type PullRequestChipModel,
  type PullRequestPill,
} from "./pull-request-signal";
import type { SessionPullRequestFacts, SessionPullRequestLookup } from "./session-pull-request";

export type SessionLinkedWorkItem = components["schemas"]["SessionLinkedWorkItem"];
export type SessionLinkedWorkSummary = components["schemas"]["SessionLinkedWorkSummary"];
export type SessionLinkedWorkResponse = components["schemas"]["SessionLinkedWorkResponse"];
export type SessionWorkLinkRequest = components["schemas"]["SessionWorkLinkRequest"];
export type SessionWorkCandidate = components["schemas"]["WorkCandidate"];
export type SessionWorkCandidates = components["schemas"]["WorkCandidates"];

/** Where the session's process runs: the closing line of the list. */
export interface SessionRunsIn {
  kind: "project" | "worktree";
  name: string;
}

export type LinkGroupId = "needs-you" | "in-progress" | "done";

export const linkGroupLabels = (locale: Locale): Record<LinkGroupId, string> => ({
  get "needs-you"() {
    return m.session_status_needs_you({}, { locale });
  },
  get "in-progress"() {
    return m.session_status_in_progress({}, { locale });
  },
  get done() {
    return m.session_status_done({}, { locale });
  },
});

// The static design drafts use English labels.
export const LINK_GROUP_LABEL = linkGroupLabels("en");

/** Past this many items the list groups by Needs you, In progress and Done. */
export const LIST_GROUPS_MIN = 5;
/** Past this many items Done starts folded. */
export const LIST_FOLD_DONE_MIN = 7;
/** Past this many items the list offers a filter. */
export const LIST_SEARCH_MIN = 9;

/** A read that has not answered yet is a pending lookup, never "no pull request". */
const PENDING_LOOKUP: SessionPullRequestLookup = {
  state: "pending",
  cause: "",
  observed_at: null,
  stale: false,
};

/** Unique within one list: the daemon dedupes on these same identities. */
export function linkKey(item: SessionLinkedWorkItem): string {
  const number = linkNumber(item);
  return number === null ? `${item.repository}:${item.branch}` : `${item.repository}:#${number}`;
}

/** The observed pull request's number, else the one stored on the link. */
export function linkNumber(item: SessionLinkedWorkItem): number | null {
  return item.pull_request?.number ?? item.pr_number ?? null;
}

export function linkFacts(item: SessionLinkedWorkItem): SessionPullRequestFacts {
  return {
    branch: item.branch,
    pull_request: item.pull_request,
    pull_request_lookup: item.pull_request_lookup ?? PENDING_LOOKUP,
  };
}

export function linkChip(item: SessionLinkedWorkItem, locale: Locale): PullRequestChipModel {
  const chip = pullRequestChipModel(linkFacts(item), locale);
  if (!chip)
    throw new Error(
      m.session_status_linked_work_on_branch_has_no_branch({ branch: item.branch }, { locale })
    );
  return chip;
}

/** A rolled-up item belongs to a child session: it reads on the parent and is managed there. */
export function isRolledUp(item: SessionLinkedWorkItem): boolean {
  return Boolean(item.source_session_id);
}

function needsYou(item: SessionLinkedWorkItem, locale: Locale): boolean {
  const chip = linkChip(item, locale);
  return chip.kind === "pull-request" && chip.signals.some(part => part.tone === "destructive");
}

function linkGroup(item: SessionLinkedWorkItem, locale: Locale): LinkGroupId {
  const pr = item.pull_request;
  if (pr && pr.state !== "open") return "done";
  return needsYou(item, locale) ? "needs-you" : "in-progress";
}

export interface LinkGroup {
  id: LinkGroupId;
  items: SessionLinkedWorkItem[];
}

const GROUP_ORDER: readonly LinkGroupId[] = ["needs-you", "in-progress", "done"];

export function groupLinks(
  items: readonly SessionLinkedWorkItem[],
  locale: Locale = getLocale()
): LinkGroup[] {
  return GROUP_ORDER.flatMap(id => {
    const members = items.filter(item => linkGroup(item, locale) === id);
    return members.length > 0 ? [{ id, items: members }] : [];
  });
}

/** The daemon's first item, the same one its catalog summary names as the lead. */
export function leadLink(items: readonly SessionLinkedWorkItem[]): SessionLinkedWorkItem | null {
  return items[0] ?? null;
}

export function needsYouCount(
  items: readonly SessionLinkedWorkItem[],
  locale: Locale = getLocale()
): number {
  return items.filter(item => needsYou(item, locale)).length;
}

export function needsYouLabel(count: number, locale: Locale = getLocale()): string {
  return m.session_status_count_verb_you(
    {
      count,
      verb:
        count === 1
          ? m.session_status_needs({}, { locale })
          : m.session_status_need({}, { locale }),
    },
    { locale }
  );
}

function moreCountLabel(rest: number, allPullRequests: boolean, locale: Locale): string | null {
  if (rest <= 0) return null;
  if (!allPullRequests) return m.session_status_rest_more({ rest }, { locale });
  return `+${rest} ${rest === 1 ? "PR" : "PRs"}`;
}

/** How much is linked, for the header's one label when there is more than one item. */
export interface LinkedWorkCount {
  total: number;
  /** Whether every item is a pull request, so the label can say PRs. */
  allPullRequests: boolean;
  needsYou: number;
}

export function linkCount(
  items: readonly SessionLinkedWorkItem[],
  locale: Locale = getLocale()
): LinkedWorkCount {
  return {
    total: items.length,
    allPullRequests: items.every(item => linkNumber(item) !== null),
    needsYou: needsYouCount(items, locale),
  };
}

/** The same count from the catalog summary, before the list answers. */
export function summaryLinkCount(summary: SessionLinkedWorkSummary): LinkedWorkCount {
  return {
    total: summary.total,
    allPullRequests: summary.pull_requests === summary.total,
    needsYou: summary.needs_you,
  };
}

/** `8 linked PRs` when every item is a pull request, `8 linked` when one is not. */
export function linkedCountLabel(
  { total, allPullRequests }: LinkedWorkCount,
  locale: Locale = getLocale()
): string {
  if (!allPullRequests) return m.session_status_total_linked({ total }, { locale });
  return m.session_status_total_linked_detail1(
    { total, detail1: total === 1 ? "PR" : "PRs" },
    { locale }
  );
}

/** `+3 PRs` past the catalog summary's lead, `+3 more` when the rest are not all pull requests. */
export function summaryMoreLabel(
  summary: SessionLinkedWorkSummary,
  locale: Locale = getLocale()
): string | null {
  const rest = summary.total - 1;
  const leadIsPullRequest = summary.lead ? linkNumber(summary.lead) !== null : false;
  return moreCountLabel(rest, summary.pull_requests - Number(leadIsPullRequest) === rest, locale);
}

/** The item's name in one short phrase, for toasts. */
export function linkShortName(item: SessionLinkedWorkItem, locale: Locale = getLocale()): string {
  const number = linkNumber(item);
  if (number !== null) return `#${number}`;
  return item.worktree_name
    ? m.session_status_worktree_worktree_name({ worktree_name: item.worktree_name }, { locale })
    : m.session_status_branch_branch_2({ branch: item.branch }, { locale });
}

/** Says what did not happen, because that is what a person worries about after unlinking. */
export function linkUnlinkedNote(
  item: SessionLinkedWorkItem,
  locale: Locale = getLocale()
): string {
  return linkNumber(item) !== null
    ? m.session_status_its_still_on_value_only_the_link_to(
        {
          value: repositoryForgeName(item.repository, locale),
        },
        { locale }
      )
    : m.session_status_its_files_are_untouched_only_the_link_to({}, { locale });
}

/** What a row calls the item: its title, else the worktree, else the branch. */
export function linkTitle(item: SessionLinkedWorkItem): string {
  const title = item.pull_request?.title?.trim();
  if (title) return title;
  if (linkNumber(item) !== null) return item.branch;
  return item.worktree_name || item.branch;
}

export function matchesLink(item: SessionLinkedWorkItem, query: string): boolean {
  const needle = foldSearchText(query.trim().replace(/^#/, ""));
  if (needle === "") return true;
  const number = linkNumber(item);
  return [
    item.pull_request?.title,
    item.branch,
    item.worktree_name,
    number === null ? null : String(number),
  ].some(value => value && searchTextIncludes(value, needle));
}

/**
 * Who put the item here, only for the exceptions: work the session made itself is the expected
 * case, and a rolled-up item names its child instead.
 */
export function linkSourceLabel(
  item: SessionLinkedWorkItem,
  agentLabel: string,
  locale: Locale = getLocale()
): string | null {
  if (isRolledUp(item)) return null;
  if (item.provenance === "user") return m.session_status_added_by_you({}, { locale });
  return item.provenance === "agent"
    ? m.session_status_added_by_agent_label({ agent_label: agentLabel }, { locale })
    : null;
}

/** The fact a rolled-up row reads on line two. */
export function linkOriginLabel(
  item: SessionLinkedWorkItem,
  locale: Locale = getLocale()
): string | null {
  if (!isRolledUp(item)) return null;
  return m.session_status_from_value(
    {
      value: item.source_session_title?.trim() || m.session_status_a_child_session({}, { locale }),
    },
    { locale }
  );
}

/** The one status a row shows: the board card's words, else the plainest fact that is left. */
export function linkStatus(
  item: SessionLinkedWorkItem,
  locale: Locale = getLocale()
): PullRequestPill {
  const chip = linkChip(item, locale);
  if (chip.kind === "branch") {
    // A stored number means a pull request exists; only its facts are missing.
    const unknown =
      chip.marker === "unavailable" || chip.marker === "incomplete" || !!item.pr_number;
    return {
      label: unknown
        ? m.session_status_pr_status_unknown({}, { locale })
        : m.session_status_no_pull_request_yet({}, { locale }),
      tone: "neutral",
    };
  }
  const { pull_request: pr, pull_request_lookup: lookup } = linkFacts(item);
  const pill = pullRequestPill(pr, lookup, locale);
  if (pill) return chip.stale ? { ...pill, tone: "neutral" } : pill;
  if (pr?.checks.state === "pending") {
    return {
      label: m.session_status_pending_checks_pending({ pending: pr.checks.pending }, { locale }),
      tone: "neutral",
    };
  }
  const approved = pr?.review_decision === "approved";
  return {
    label: approved
      ? m.session_status_approved({}, { locale })
      : m.session_status_review_required({}, { locale }),
    tone: "neutral",
  };
}

/** Why the status can't be trusted, when it can't. */
export function linkCaution(item: SessionLinkedWorkItem, locale: Locale): string | null {
  const chip = linkChip(item, locale);
  if (chip.kind === "pull-request") return chip.causeText;
  return chip.marker === "unavailable" || chip.marker === "incomplete" ? chip.detail : null;
}

/** The session's own branch: only this item can take the session's exit actions and refresh. */
export function isOwnBranch(
  item: SessionLinkedWorkItem,
  session: Pick<SessionPayload, "branch">
): boolean {
  return !isRolledUp(item) && item.branch === session.branch;
}

/** The catalog summary's lead as a card reads it: the lead PR replaces the session's own facts. */
export function linkedSessionFacts(session: SessionPayload): SessionPayload {
  const summary = session.linked_work;
  if (!summary?.lead) return session;
  const facts = linkFacts(summary.lead);
  // `+3 PRs` takes the branch's place: with several items, one branch says little.
  return { ...session, ...facts, branch: summary.total > 1 ? "" : facts.branch };
}

/** What undoing an unlink, or adding a picked item, sends. */
export function linkRequest(item: {
  repository?: string;
  branch: string;
  pr_number?: number;
}): SessionWorkLinkRequest {
  return {
    branch: item.branch,
    ...(item.repository ? { repository: item.repository } : {}),
    ...(item.pr_number ? { pr_number: item.pr_number } : {}),
  };
}

/** The candidate's identity, comparable with what `linkedCandidateKeys` collects. */
export function candidateKey(candidate: SessionWorkCandidate): string {
  return candidate.pr_number
    ? `${candidate.repository}:#${candidate.pr_number}`
    : `${candidate.repository}:${candidate.branch}`;
}

export interface SessionLinkFailure {
  candidate: SessionWorkCandidate;
  cause: unknown;
}

/** Names what is still unlinked, because the rest of the selection went through. */
export function linkFailureMessage(
  failures: readonly SessionLinkFailure[],
  locale: Locale
): string | null {
  if (failures.length === 0) return null;
  const names = failures.map(({ candidate }) =>
    candidate.pr_number ? `#${candidate.pr_number}` : candidate.branch
  );
  const causes = failures.flatMap(({ cause }) =>
    cause instanceof Error && cause.message ? [cause.message] : []
  );
  const reason = [...new Set(causes)].join("; ");
  return m.session_status_couldnt_link_value_detail1(
    {
      value: names.join(", "),
      detail1: reason ? `: ${reason}` : ".",
    },
    { locale }
  );
}

/** Refused forks in one sentence, so a selection reads as one refusal. */
export function linkForkTitle(numbers: readonly number[], locale: Locale = getLocale()): string {
  const names = numbers.map(number => `#${number}`).join(", ");
  return numbers.length === 1
    ? m.session_status_names_comes_from_a_fork({ names }, { locale })
    : m.session_status_names_come_from_forks({ names }, { locale });
}

/**
 * What the picker marks as already linked: both identities of the session's direct items. A
 * rolled-up item stays pickable, because a direct link is a different statement about the session.
 */
export function linkedCandidateKeys(items: readonly SessionLinkedWorkItem[]): ReadonlySet<string> {
  const keys = new Set<string>();
  for (const item of items) {
    if (isRolledUp(item)) continue;
    keys.add(linkKey(item));
    keys.add(`${item.repository}:${item.branch}`);
  }
  return keys;
}

export function candidateIsLinked(
  candidate: SessionWorkCandidate,
  linked: ReadonlySet<string>
): boolean {
  // A reused branch can hold a newer PR: only the same number is already linked.
  return linked.has(candidateKey(candidate));
}
