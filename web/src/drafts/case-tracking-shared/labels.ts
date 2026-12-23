/** Every closed set of the read model in the language of the reader. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import type { StateGlyphState } from "@compozy/ui";

import { clock, duration, list, plural, type CountMessage } from "./format";
import type {
  Attempt,
  AttemptStatus,
  Case,
  CaseEvent,
  CaseOutcome,
  CaseState,
  Evidence,
  Gap,
  Link,
  RelationKind,
  Role,
  Step,
} from "./model";
import { outcomeOf } from "./statement";

type Message = (inputs: Record<string, never>, options: { locale: Locale }) => string;

const CASE_STATE: Record<CaseState, Message> = {
  in_progress: m.cases_state_in_progress,
  needs_operator: m.cases_state_needs_operator,
  stalled: m.cases_state_stalled,
  delivered: m.cases_state_delivered,
  resolved: m.cases_state_resolved,
  no_action: m.cases_state_no_action,
  failed: m.cases_state_failed,
  regressed: m.cases_state_regressed,
  settled: m.cases_state_settled,
  unknown: m.cases_state_unknown,
};

/** An ended case can still show a result that is not a success, such as a draft pull request. */
export const caseStateLabel = (state: CaseState, locale: Locale, withResult = false) =>
  state === "settled" && withResult
    ? m.cases_state_settled_result({}, { locale })
    : CASE_STATE[state]({}, { locale });

const PATH: Record<Case["path_kind"], Message> = {
  main: m.cases_path_main,
  current: m.cases_path_current,
  last_tried: m.cases_path_last_tried,
};

/** What the path proves: a result, live work, or only the last try (BR-02). */
export const pathTitle = (kind: Case["path_kind"], locale: Locale) => PATH[kind]({}, { locale });

export const ATTEMPT_GLYPH: Record<AttemptStatus, StateGlyphState> = {
  queued: "queued",
  running: "running",
  waiting: "idle",
  completed: "done",
  failed: "failed",
  canceled: "stopped",
  interrupted: "stopped",
  stalled: "failed",
  unknown: "idle",
};

const ATTEMPT: Record<AttemptStatus, Message> = {
  queued: m.cases_attempt_queued,
  running: m.cases_attempt_running,
  waiting: m.cases_attempt_waiting,
  completed: m.cases_attempt_completed,
  failed: m.cases_attempt_failed,
  canceled: m.cases_attempt_canceled,
  interrupted: m.cases_attempt_interrupted,
  stalled: m.cases_attempt_stalled,
  unknown: m.cases_attempt_unknown,
};

export function attemptLabel(attempt: Attempt, locale: Locale): string {
  if (attempt.waiting_on === "operator") return m.cases_attempt_needs_you({}, { locale });
  if (attempt.stated?.kind === "rejected") return m.cases_attempt_rejected({}, { locale });
  return ATTEMPT[attempt.status]({}, { locale });
}

/** What the operator is asked. A request without a title still says what kind it is. */
export function questionText({ waiting_for: request }: Attempt, locale: Locale): string | null {
  if (!request) return null;
  if (request.title) return request.title;
  return request.kind === "permission"
    ? m.cases_asks_permission({}, { locale })
    : m.cases_asks_question({}, { locale });
}

/** The words of the caller. A denied session keeps its place and shows no text. */
export function attemptTitle(attempt: Attempt, locale: Locale): string {
  if (attempt.session?.accessible === false) return m.cases_gap_access_denied({}, { locale });
  return attempt.title;
}

export type CountedStatus = AttemptStatus | "needs_you";

const COUNT: Record<CountedStatus, [CountMessage, CountMessage]> = {
  queued: [m.cases_count_queued_one, m.cases_count_queued_other],
  running: [m.cases_count_running_one, m.cases_count_running_other],
  waiting: [m.cases_count_waiting_one, m.cases_count_waiting_other],
  completed: [m.cases_count_completed_one, m.cases_count_completed_other],
  failed: [m.cases_count_failed_one, m.cases_count_failed_other],
  canceled: [m.cases_count_canceled_one, m.cases_count_canceled_other],
  interrupted: [m.cases_count_interrupted_one, m.cases_count_interrupted_other],
  stalled: [m.cases_count_stalled_one, m.cases_count_stalled_other],
  unknown: [m.cases_count_unknown_one, m.cases_count_unknown_other],
  needs_you: [m.cases_count_needs_you_one, m.cases_count_needs_you_other],
};

export const outcomeCount = (status: CountedStatus, count: number, locale: Locale) =>
  plural(count, ...COUNT[status], locale);

const PART: Record<RelationKind, [CountMessage, CountMessage]> = {
  retry: [m.cases_part_retry_one, m.cases_part_retry_other],
  again: [m.cases_part_again_one, m.cases_part_again_other],
  resumed: [m.cases_part_resumed_one, m.cases_part_resumed_other],
  separate: [m.cases_part_separate_one, m.cases_part_separate_other],
};
const PARTS = Object.keys(PART) as RelationKind[];

/** How the attempts of a whole step relate. It is right before any page of attempts loads. */
export function attemptsLabel(steps: readonly Step[], locale: Locale): string {
  const total = steps.reduce((sum, step) => sum + step.attempts_total, 0);
  const counted = PARTS.flatMap(kind => {
    const count = steps.reduce((sum, step) => sum + (step.relation_counts?.[kind] ?? 0), 0);
    return count > 0 ? [{ kind, count }] : [];
  });
  const [only] = counted;
  if (!only) return plural(total, m.cases_attempts_one, m.cases_attempts_other, locale);
  if (only.kind === "separate" && only.count === total - 1) {
    return plural(total, m.cases_attempts_separate_one, m.cases_attempts_separate_other, locale);
  }
  const parts = list(
    counted.map(part => plural(part.count, ...PART[part.kind], locale)),
    locale
  );
  return plural(
    total,
    (input, options) => m.cases_attempts_parts_one({ ...input, parts }, options),
    (input, options) => m.cases_attempts_parts_other({ ...input, parts }, options),
    locale
  );
}

export const attemptsCount = (total: number, locale: Locale) =>
  plural(total, m.cases_attempts_one, m.cases_attempts_other, locale);

export const seenAgainText = (
  { count, last_at }: NonNullable<Case["seen_again"]>,
  locale: Locale
) => {
  const time = clock(last_at, locale);
  return plural(
    count,
    (input, options) => m.cases_seen_again_one({ ...input, time }, options),
    (input, options) => m.cases_seen_again_other({ ...input, time }, options),
    locale
  );
};

const RELATION: Record<RelationKind, Message> = {
  retry: m.cases_relation_retry,
  again: m.cases_relation_again,
  resumed: m.cases_relation_resumed,
  separate: m.cases_relation_separate,
};

export const relationLabel = (kind: RelationKind, locale: Locale) => RELATION[kind]({}, { locale });

const PULL_REQUEST = {
  draft: m.cases_pr_draft,
  open: m.cases_pr_open,
  merged: m.cases_pr_merged,
  closed: m.cases_pr_closed,
  unknown: m.cases_pr_unknown,
};

const OUTCOME: Record<string, Message> = {
  resolved: m.cases_state_resolved,
  no_action: m.cases_outcome_no_action,
  spec_recommended: m.cases_outcome_spec,
  failed: m.cases_outcome_failed,
};

/** A known kind has a translated label. An unknown kind keeps the words of its origin (US-021). */
export function outcomeLabel(outcome: CaseOutcome, locale: Locale): string {
  const { artifact, kind, label } = outcome;
  if (kind === "pull_request" && artifact) {
    return PULL_REQUEST[artifact.state]({ ref: artifact.ref }, { locale });
  }
  return OUTCOME[kind]?.({}, { locale }) ?? label ?? kind;
}

const ROLE: Record<Role, Message> = {
  implementation: m.cases_role_implementation,
  research: m.cases_role_research,
  review: m.cases_role_review,
  design: m.cases_role_design,
  test: m.cases_role_test,
};

/** The roles are a closed list today. A new one keeps its own name. */
export const roleLabel = (role: string, locale: Locale) =>
  (Object.hasOwn(ROLE, role) ? ROLE[role as Role] : null)?.({}, { locale }) ?? role;

/** One agent in one role, as text of a sentence or of an accessible name. */
export function agentText({ label, role }: Pick<Step, "label" | "role">, locale: Locale): string {
  if (!label) return m.cases_graph_no_access({}, { locale });
  return role
    ? m.cases_agent_role({ agent: label, role: roleLabel(role, locale) }, { locale })
    : label;
}

export function stepLabel(data: Case, step: Step, locale: Locale): string {
  if (step.kind === "origin") {
    return data.origin.accessible ? step.label : m.cases_origin_denied({}, { locale });
  }
  if (step.kind !== "outcome") return agentText(step, locale);
  const kind = outcomeOf(data, step)?.kind;
  if (kind === "pull_request") return m.cases_step_pull_request({}, { locale });
  if (kind === "spec_recommended") return m.cases_step_spec_cycle({}, { locale });
  return m.cases_step_result({}, { locale });
}

export function statedBy(data: Case, outcome: CaseOutcome, locale: Locale): string {
  if (outcome.stated_by === "operator") return m.cases_stated_operator({}, { locale });
  if (outcome.stated_by === "forge") return m.cases_stated_forge({}, { locale });
  if (outcome.stated_by === "origin") {
    return m.cases_stated_origin({ source: data.origin.label }, { locale });
  }
  const step = data.steps.find(item =>
    item.attempts.some(attempt => attempt.id === outcome.attempt_id)
  );
  return m.cases_stated_agent({ agent: step ? agentText(step, locale) : "" }, { locale });
}

const EVIDENCE: Record<Evidence, { label: Message; help: Message }> = {
  recorded: { label: m.cases_evidence_recorded, help: m.cases_evidence_recorded_help },
  derived: { label: m.cases_evidence_derived, help: m.cases_evidence_derived_help },
  unknown: { label: m.cases_evidence_unknown, help: m.cases_evidence_unknown_help },
};

export const evidenceText = (evidence: Evidence, locale: Locale) => ({
  label: EVIDENCE[evidence].label({}, { locale }),
  help: EVIDENCE[evidence].help({}, { locale }),
});

const RULE: Record<string, Message> = {
  follows_failed_attempt: m.cases_rule_follows_failed_attempt,
  follows_completed_attempt: m.cases_rule_follows_completed_attempt,
  overlaps_earlier: m.cases_rule_overlaps_earlier,
  different_signal: m.cases_rule_different_signal,
  prior_subagent: m.cases_rule_prior_subagent,
  same_session: m.cases_rule_same_session,
  session_branch: m.cases_rule_session_branch,
  unique_signal_key: m.cases_rule_unique_signal_key,
};

/** A known rule has a sentence. The name of any other rule is an identifier and stays as it is. */
export const ruleLabel = (rule: string, locale: Locale) => RULE[rule]?.({}, { locale }) ?? rule;

/** Whole sentences, so a translation can reorder both names. `to: null`: an agent without access. */
export function linkText(
  kind: Link["kind"],
  from: string,
  to: string | null,
  locale: Locale
): string {
  if (to === null) return m.cases_link_no_access({ from }, { locale });
  switch (kind) {
    case "collected":
      return m.cases_link_collected({ from }, { locale });
    case "proposed":
      return m.cases_link_proposed({ from }, { locale });
    case "picked":
      return m.cases_link_picked({ from }, { locale });
    case "queued":
      return m.cases_link_queued({ from }, { locale });
    case "prompted":
      return m.cases_link_prompted({ from, to }, { locale });
    default:
      return m.cases_link_delegated({ from, to }, { locale });
  }
}

export function gapLabel(gap: Gap, agent: string, locale: Locale): string {
  switch (gap.kind) {
    case "session_deleted":
      return m.cases_gap_session_deleted({}, { locale });
    case "journal_cleared":
      return m.cases_gap_journal_cleared({}, { locale });
    case "link_missing":
      return m.cases_gap_link_missing({ agent }, { locale });
    case "creator_missing":
      return m.cases_gap_creator_missing({}, { locale });
    case "event_expired":
      return m.cases_gap_event_expired({}, { locale });
    case "access_denied":
      return m.cases_gap_access_denied({}, { locale });
    default:
      return m.cases_gap_not_recorded({}, { locale });
  }
}

const GAP_HELP: Partial<Record<Gap["kind"], Message>> = {
  session_deleted: m.cases_gap_session_deleted_help,
  journal_cleared: m.cases_gap_journal_cleared_help,
  access_denied: m.cases_gap_access_denied_help,
};

export const gapHelp = (kind: Gap["kind"], locale: Locale) =>
  GAP_HELP[kind]?.({}, { locale }) ?? null;

const EVENT: Record<CaseEvent["kind"], Message> = {
  signal_collected: m.cases_event_signal_collected,
  proposed: m.cases_event_proposed,
  picked: m.cases_event_picked,
  delegated: m.cases_event_delegated,
  returned: m.cases_event_returned,
  failed: m.cases_event_failed,
  retried: m.cases_event_retried,
  stalled: m.cases_event_stalled,
  resumed: m.cases_event_resumed,
  waiting_operator: m.cases_event_waiting_operator,
  interrupted: m.cases_event_interrupted,
  canceled: m.cases_event_canceled,
  prompted: m.cases_event_prompted,
  rejected: m.cases_attempt_rejected,
  withdrawn: m.cases_event_withdrawn,
  outcome: m.cases_event_outcome,
};

export const eventLabel = (kind: CaseEvent["kind"], locale: Locale) => EVENT[kind]({}, { locale });

export function attemptDuration(attempt: Attempt, locale: Locale): string | null {
  if (!attempt.started_at || !attempt.ended_at) return null;
  return duration(Date.parse(attempt.ended_at) - Date.parse(attempt.started_at), locale);
}

const ENDED = new Set<AttemptStatus>([
  "completed",
  "failed",
  "canceled",
  "interrupted",
  "stalled",
  "unknown",
]);

/** An ended attempt with no recorded end says so. It never gets a length. */
export function attemptTime(attempt: Attempt, locale: Locale): string | null {
  if (!attempt.started_at) return null;
  const from = clock(attempt.started_at, locale);
  const length = attemptDuration(attempt, locale);
  if (attempt.ended_at && length) {
    const to = clock(attempt.ended_at, locale);
    return m.cases_time_range({ from, to, duration: length }, { locale });
  }
  return ENDED.has(attempt.status)
    ? m.cases_time_no_end({ from }, { locale })
    : m.cases_time_live({ from }, { locale });
}
