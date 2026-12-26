import type { PromptSend, PromptSendMode, SendPromptResult } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_composer";
import { mobile_errors_try_again } from "@compozy/i18n/messages/mobile_errors";
import { mobile_transcript_sign_in_on } from "@compozy/i18n/messages/mobile_transcript";

import { providerNeedsLogin, type ComputerApiError } from "@/data/api-error";

type Word = (inputs: Record<string, never>, options: { locale: Locale }) => string;

/** The outcome in one or two words. */
const LEAD = {
  not_sent: m.mobile_composer_lead_not_sent,
  not_queued: m.mobile_composer_lead_not_queued,
  not_removed: m.mobile_composer_lead_not_removed,
  not_steered: m.mobile_composer_lead_not_steered,
  not_saved: m.mobile_composer_lead_not_saved,
  steering: m.mobile_composer_lead_steering,
  queued: m.mobile_composer_lead_queued,
  replaced: m.mobile_composer_lead_replaced,
  interrupting: m.mobile_composer_lead_interrupting,
  turn_ended: m.mobile_composer_lead_turn_ended,
} satisfies Record<string, Word>;

/** What the outcome means for the user. */
const REST = {
  session_stopped: m.mobile_composer_rest_session_stopped,
  queue_full: m.mobile_composer_rest_queue_full,
  changed_while_sending: m.mobile_composer_rest_changed_while_sending,
  waits_for_tool: m.mobile_composer_rest_waits_for_tool,
  after_tool: m.mobile_composer_rest_after_tool,
  seen_after_turn: m.mobile_composer_rest_seen_after_turn,
  no_guidance: m.mobile_composer_rest_no_guidance,
  delivered: m.mobile_composer_rest_delivered,
  runs_after_turn: m.mobile_composer_rest_runs_after_turn,
  stops_then_runs: m.mobile_composer_rest_stops_then_runs,
  in_later: m.mobile_composer_rest_in_later,
  sent_as_next: m.mobile_composer_rest_sent_as_next,
  no_answer: m.mobile_composer_rest_no_answer,
  left_queue: m.mobile_composer_rest_left_queue,
  /** The computer refused and did not say why. */
  try_again: mobile_errors_try_again,
  worktree_missing: m.mobile_composer_worktree_missing,
} satisfies Record<string, Word>;

export type FeedbackLead = keyof typeof LEAD;
/** A known reason, or the computer's own text, which stays in its language. */
export type FeedbackRest = keyof typeof REST | { text: string };

/** The computer's own text for a refusal that the app does not know. */
export function refusalRest({ reason, code }: ComputerApiError): FeedbackRest {
  if (code === "worktree_missing") return "worktree_missing";
  return reason === null ? "try_again" : { text: reason };
}

/** What happened to the last message. It has no words, because a store keeps it. */
export interface SendFeedback {
  kind: "queued" | "steering" | "interrupting" | "sent" | "refused";
  lead: FeedbackLead;
  rest: FeedbackRest;
  /** The place in the queue, when the computer reported it. */
  position?: number;
  needsLogin?: boolean;
}

/** The feedback in the words of the desktop composer. */
export function sendFeedbackText(
  { lead, rest, position, needsLogin }: SendFeedback,
  locale: Locale,
  computerName?: string
) {
  const detail = typeof rest === "string" ? REST[rest]({}, { locale }) : rest.text;
  const guidance =
    needsLogin && computerName
      ? mobile_transcript_sign_in_on({ computer: computerName }, { locale })
      : null;
  return {
    lead:
      lead === "queued" && position
        ? m.mobile_composer_lead_queued_position({ position }, { locale })
        : LEAD[lead]({}, { locale }),
    rest: guidance ? (rest === "try_again" ? guidance : `${detail}\n${guidance}`) : detail,
  };
}

/** Refusals that a retry cannot change. The user must edit the message or choose another mode. */
const FINAL_REFUSAL: Record<string, Pick<SendFeedback, "lead" | "rest">> = {
  session_not_promptable: { lead: "not_sent", rest: "session_stopped" },
  queue_full: { lead: "not_queued", rest: "queue_full" },
  send_conflict: { lead: "not_sent", rest: "changed_while_sending" },
};

/** True when the same message can never go out, so the draft goes back to the field. */
export function isFinalRefusal({ status, code }: ComputerApiError): boolean {
  return status > 0 && code !== null && code in FINAL_REFUSAL;
}

/** The computer's reason. Null when no answer arrived: the message row already says "Not sent". */
export function refusalFeedback(error: ComputerApiError): SendFeedback | null {
  if (error.status === 0) return null;
  const known = isFinalRefusal(error) ? FINAL_REFUSAL[error.code!] : undefined;
  return {
    kind: "refused",
    ...(providerNeedsLogin(error.code) && { needsLogin: true }),
    ...(known ?? { lead: "not_sent", rest: refusalRest(error) }),
  };
}

function steeringFeedback(delivery: SendPromptResult["steer_delivery"]): SendFeedback {
  switch (delivery) {
    case "pending_boundary":
      return { kind: "steering", lead: "steering", rest: "waits_for_tool" };
    case "pending_injection":
      return { kind: "steering", lead: "steering", rest: "after_tool" };
    case "after_turn":
      return { kind: "queued", lead: "queued", rest: "seen_after_turn" };
    case "interrupt_fallback":
      return { kind: "interrupting", lead: "replaced", rest: "no_guidance" };
    default:
      return { kind: "steering", lead: "steering", rest: "delivered" };
  }
}

/** The computer's answer. Null for a message that simply started a turn. */
export function sendFeedback(
  { mode }: Pick<PromptSend, "mode">,
  result: Pick<SendPromptResult, "disposition" | "queue_position" | "steer_delivery">
): SendFeedback | null {
  switch (result.disposition) {
    case "steering":
      return steeringFeedback(result.steer_delivery);
    case "queued":
      return {
        kind: "queued",
        lead: "queued",
        rest: "runs_after_turn",
        position: result.queue_position || undefined,
      };
    case "interrupting":
      return { kind: "interrupting", lead: "interrupting", rest: "stops_then_runs" };
    case "later":
      return { kind: "queued", lead: "queued", rest: "in_later" };
    case "direct":
      // The turn ended between the choice and its arrival.
      return mode ? { kind: "sent", lead: "turn_ended", rest: "sent_as_next" } : null;
    default:
      return null;
  }
}

const MODE: Record<PromptSendMode, { label: Word; description: Word }> = {
  queue: { label: m.mobile_composer_mode_queue, description: m.mobile_composer_mode_queue_detail },
  steer: { label: m.mobile_composer_mode_steer, description: m.mobile_composer_mode_steer_detail },
  interrupt: {
    label: m.mobile_composer_mode_interrupt,
    description: m.mobile_composer_mode_interrupt_detail,
  },
};

/** The name of a way to send, and what it does to the running turn. */
export function sendModeText(mode: PromptSendMode, locale: Locale) {
  const { label, description } = MODE[mode];
  return { label: label({}, { locale }), description: description({}, { locale }) };
}

/**
 * The ways to send while a turn runs. The end of a turn that stops cannot take guidance, so only
 * the queue stays. A full queue takes nothing more, so its choice is absent.
 */
export function sendModeChoices(input: {
  stopping: boolean;
  queueFull: boolean;
}): PromptSendMode[] {
  if (input.stopping) return input.queueFull ? [] : ["queue"];
  return input.queueFull ? ["steer", "interrupt"] : ["queue", "steer", "interrupt"];
}
