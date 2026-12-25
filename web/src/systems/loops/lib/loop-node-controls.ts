import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { isOpenWait, type LoopNodeLifecycle } from "./loop-node-lifecycle";
import { isTerminalLoopStatus } from "./loop-formatters";
import { quarantineEntryNeedsWatchAmend } from "./loop-quarantine-entry";

/**
 * Node + run verb gating (DESIGN-LESSONS L12, SD-007): a control renders only for
 * a state the payload declares. The daemon owns the transition; these lists own
 * nothing but *which request is offerable right now*, so the run page, the row
 * menus, and the inventory can never disagree — and can never surface a verb the
 * daemon would reject.
 *
 * The vocabulary is the public contract's, verbatim:
 * pause `mode` is `drain | cancel`; resume `mode` is
 * `plain | reset_attempts | immediate`; cancel/requeue carry only a reason.
 */

export type LoopNodeVerb =
  | "pause"
  | "resume"
  | "resume-reset-attempts"
  | "resume-immediate"
  | "resume-wait"
  | "cancel"
  | "requeue"
  | "open-quarantine"
  | "amend"
  | "rerun";

export type LoopRunVerb = "pause" | "resume" | "cancel";

/** The `mode` value each resume verb posts. */
export const LOOP_NODE_RESUME_MODES = {
  resume: "plain",
  "resume-reset-attempts": "reset_attempts",
  "resume-immediate": "immediate",
} as const satisfies Record<string, string>;

/** The `mode` value each pause choice posts. */
export const LOOP_NODE_PAUSE_MODES = {
  drain: "drain",
  cancel: "cancel",
} as const satisfies Record<string, string>;

export type LoopNodePauseMode = keyof typeof LOOP_NODE_PAUSE_MODES;

/** The item the daemon still exposes as resumable, excluding settled wait history. */
export function loopNodeWaitResumeItemIndex(node: LoopNodeLifecycle): number | undefined {
  return node.waits.find(isOpenWait)?.itemIndex;
}

/**
 * Verbs offerable for one node, in menu order.
 *
 * - `running` — pause / cancel. No resume (nothing is parked) and no
 *   requeue (nothing needs a decision).
 * - `retrying` — same set: pausing a backoff parks the pending retry, and
 *   skipping the backoff is the two-step Pause → Resume now (`immediate`).
 * - `paused` — the three resume modes plus cancel; requeue stays absent
 *   because a paused node was never quarantined.
 * - `waiting` — resume takes a payload validated against the wait; the other
 *   resume modes do not apply to a wait cell.
 * - `quarantined` — requeue is the recovery verb; resume is not offered.
 * - `canceled` — the settled node offers nothing.
 */
export function loopNodeVerbs(
  node: LoopNodeLifecycle,
  runStatus: string | null | undefined,
  timetravel?: LoopNodeTimetravelCapability
): LoopNodeVerb[] {
  // A terminal run has no live work to act on; the daemon answers every verb
  // with a refusal. What survives is time travel — amend and rerun read history
  // rather than steer a run — so a settled run offers those and nothing else.
  const timeTravelVerbs = loopNodeTimetravelVerbs(node, runStatus, timetravel);
  if (isTerminalLoopStatus(runStatus)) return timeTravelVerbs;
  if (node.cancelState !== "") return [];
  if (node.quarantined) {
    return quarantineEntryNeedsWatchAmend(node.quarantineEntry)
      ? ["open-quarantine", "cancel"]
      : ["open-quarantine", "requeue", "cancel"];
  }
  if (node.paused) {
    return ["resume", "resume-reset-attempts", "resume-immediate", ...timeTravelVerbs, "cancel"];
  }
  if (loopNodeWaitResumeItemIndex(node) !== undefined) {
    return ["resume-wait", ...timeTravelVerbs, "cancel"];
  }
  return ["pause", ...timeTravelVerbs, "cancel"];
}

export interface LoopNodeTimetravelCapability {
  hasOutputShape: boolean;
  isGenerationBusy: boolean;
}

const SETTLED_OUTPUT_STATUSES = new Set(["succeeded", "failed", "partial", "canceled"]);

function loopNodeTimetravelVerbs(
  node: LoopNodeLifecycle,
  runStatus: string | null | undefined,
  timetravel: LoopNodeTimetravelCapability | undefined
): LoopNodeVerb[] {
  if (!timetravel) return [];
  const verbs: LoopNodeVerb[] = [];
  const settled = SETTLED_OUTPUT_STATUSES.has(node.outputStatus);

  if (settled && (node.paused || node.parked) && timetravel.hasOutputShape) {
    verbs.push("amend");
  }

  if (settled && !node.parked && !node.paused && !timetravel.isGenerationBusy) {
    verbs.push("rerun");
  }

  if (isTerminalLoopStatus(runStatus)) return verbs.filter(verb => verb === "rerun");
  return verbs;
}

/**
 * Run-level verbs. Pause is valid only from `running` (the daemon rejects it
 * elsewhere, N-003); resume only from `paused`; cancel stays available for any
 * live run and immediately closes the run.
 */
export function loopRunVerbs(
  status: string | null | undefined,
  pauseRequested: boolean
): LoopRunVerb[] {
  if (isTerminalLoopStatus(status)) return [];
  const verbs: LoopRunVerb[] = [];
  if (status === "running" && !pauseRequested) verbs.push("pause");
  if (status === "paused") verbs.push("resume");
  verbs.push("cancel");
  return verbs;
}

export interface LoopNodeVerbPresentation {
  label: string;
  /** Mono trail shown beside the item — the `mode` the request actually posts. */
  mode?: string;
  destructive: boolean;
}

/**
 * Menu copy for each verb (COPY.md sentence case; a trailing ellipsis means the
 * verb opens a confirm or a form rather than firing immediately).
 */
const createLoopNodeVerbPresentation = (
  locale = getLocale()
): Record<LoopNodeVerb, LoopNodeVerbPresentation> => ({
  pause: { label: m.loops_pause({}, { locale }), destructive: false },
  resume: { label: m.loops_resume({}, { locale }), mode: "plain", destructive: false },
  "resume-reset-attempts": {
    label: m.loops_resume_reset_attempts({}, { locale }),
    mode: "reset_attempts",
    destructive: false,
  },
  "resume-immediate": {
    label: m.loops_resume_now({}, { locale }),
    mode: "immediate",
    destructive: false,
  },
  "resume-wait": { label: m.loops_resume_with_data({}, { locale }), destructive: false },
  cancel: { label: m.loops_cancel({}, { locale }), destructive: true },
  requeue: { label: m.loops_retry({}, { locale }), destructive: false },
  "open-quarantine": { label: m.loops_view_details({}, { locale }), destructive: false },
  amend: { label: m.loops_amend_output({}, { locale }), destructive: false },
  rerun: { label: m.loops_rerun_from_here({}, { locale }), destructive: false },
});

/**
 * The deterministic answer the daemon returns when a verb no longer applies
 * (PRD UI/UX: "idempotent answers render as informative, not as errors").
 *
 * The daemon's reason codes are the vocabulary — `node_not_paused`,
 * `node_not_quarantined`, `run_terminal`, `already_decided` — and its `details`
 * carry the state that won plus, for a lost race, the winning actor. Nothing
 * here is inferred: an unrecognized code falls through to the daemon's own
 * message rather than being dressed up in copy that might not be true.
 */
export interface LoopControlAnswer {
  tone: "info" | "success" | "warning";
  title: string;
  detail: string;
  /** Verbs the daemon says are valid from the actual state; may be empty. */
  allowedTransitions: string[];
  /** Mono trail: the reason code and the state that rejected the verb. */
  micro: string;
}

export interface LoopControlAnswerInput {
  code: string;
  message: string;
  actualState: string;
  allowedTransitions: string[];
  winnerActorKind: string;
  winnerActorId: string;
  winnerReason: string;
  winnerRequestedAt: string;
  /** Human label for the subject — a node id, or the run id for run verbs. */
  subject: string;
}

function winnerLabel(kind: string, id: string, locale = getLocale()): string {
  if (id !== "") return id;
  return kind === "" ? m.loops_someone_else({}, { locale }) : kind;
}

function relativeVerbList(verbs: string[], locale = getLocale()): string {
  if (verbs.length === 0) return "";
  if (verbs.length === 1) return verbs[0];
  return m.loops_value_or_count(
    { value: verbs.slice(0, -1).join(", "), count: verbs[verbs.length - 1] },
    { locale }
  );
}

export function loopControlAnswer(
  input: LoopControlAnswerInput,
  locale = getLocale()
): LoopControlAnswer {
  const micro = [
    input.code || "rejected",
    input.actualState
      ? m.loops_state_actualstate({ actualState: input.actualState }, { locale })
      : null,
  ]
    .filter(Boolean)
    .join(" · ");
  const base = { allowedTransitions: input.allowedTransitions, micro };
  switch (input.code) {
    case "node_not_paused": {
      const next = relativeVerbList(input.allowedTransitions, locale);
      return {
        ...base,
        tone: "info",
        title: m.loops_nothing_to_resume({}, { locale }),
        detail:
          m.loops_subject_isnt_paused_its_value(
            {
              subject: input.subject,
              value: input.actualState || m.loops_not_parked({}, { locale }),
            },
            { locale }
          ) + (next === "" ? "" : m.loops_from_here_you_can_next_it({ next }, { locale })),
      };
    }
    case "node_not_quarantined":
      return {
        ...base,
        tone: "info",
        title: m.loops_already_handled({}, { locale }),
        detail: m.loops_subject_is_value_nothing_left_to_retry(
          {
            subject: input.subject,
            value: input.actualState || m.loops_no_longer_waiting_for_a_decision({}, { locale }),
          },
          { locale }
        ),
      };
    case "node_amend_required":
      return {
        ...base,
        tone: "warning",
        title: m.loops_change_what_this_step_waits_for_first({}, { locale }),
        detail: m.loops_subject_still_uses_a_retired_event_or_filter(
          { subject: input.subject },
          { locale }
        ),
      };
    case "run_terminal":
      return {
        ...base,
        tone: "info",
        title: m.loops_this_run_is_closed({}, { locale }),
        detail: m.loops_the_run_ended_as_value_node_controls_no(
          { value: input.actualState || "terminal" },
          { locale }
        ),
      };
    case "already_decided": {
      const who = winnerLabel(input.winnerActorKind, input.winnerActorId, locale);
      const because = input.winnerReason === "" ? "" : ` — “${input.winnerReason}”`;
      return {
        ...base,
        tone: "success",
        title: m.loops_already_handled({}, { locale }),
        detail: m.loops_someone_got_there_first_who_already_acted_on(
          { who, subject: input.subject, because },
          { locale }
        ),
        micro: [
          micro,
          input.winnerRequestedAt === ""
            ? null
            : m.loops_winner_winnerrequestedat(
                { winnerRequestedAt: input.winnerRequestedAt },
                { locale }
              ),
        ]
          .filter(Boolean)
          .join(" · "),
      };
    }
    default:
      return {
        ...base,
        tone: "warning",
        title: m.loops_the_request_did_not_go_through({}, { locale }),
        detail: input.message,
      };
  }
}

/**
 * The `mode` a confirmed verb posts: the chosen pause mode for `pause`, the verb's fixed
 * resume mode for the resume family, and nothing for every other verb.
 */
export function loopNodeVerbCommitMode(
  verb: LoopNodeVerb,
  pauseMode: LoopNodePauseMode
): string | undefined {
  if (verb === "pause") return LOOP_NODE_PAUSE_MODES[pauseMode];
  if (verb in LOOP_NODE_RESUME_MODES) {
    return LOOP_NODE_RESUME_MODES[verb as keyof typeof LOOP_NODE_RESUME_MODES];
  }
  return undefined;
}

const loopNodeVerbPresentationByLocale = new Map<
  string,
  ReturnType<typeof createLoopNodeVerbPresentation>
>();
export function LOOP_NODE_VERB_PRESENTATION(locale = getLocale()) {
  let value = loopNodeVerbPresentationByLocale.get(locale);
  if (!value) {
    value = createLoopNodeVerbPresentation(locale);
    loopNodeVerbPresentationByLocale.set(locale, value);
  }
  return value;
}
