import {
  deliveryCheckAlert,
  isDeliveryCheckPayload,
  type DeliveryCheckAlert,
} from "@compozy/client-core";
import { reportDay } from "@compozy/client-core/always-on";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_transcript";
import * as web from "@compozy/i18n/messages/session_background";

import { countText, formatCount, type CountMessages, type Message } from "./messages";
import type { ReportRow } from "./transcript-rows";
import { asRecord, firstText, instantOf, isRecord, textOf, type UnknownRecord } from "./values";

// The reports of an always-on agent, in the words of the desktop. The phone reads them only: a
// choice, a retry and a resume need routes that the computer does not open to a phone.

type Words = Pick<ReportRow, "title" | "text">;
type Proposal = ReportRow["proposals"][number];

const PROPOSALS: CountMessages = {
  one: m.mobile_transcript_proposals_one,
  other: m.mobile_transcript_proposals_other,
};

const POSSIBLE_CHANGES: CountMessages = {
  one: web.session_background_possible_changes_one,
  other: web.session_background_possible_changes_other,
};

const DELIVERY_ALERTS: Record<DeliveryCheckAlert, { title: Message; text: Message }> = {
  needs_you: {
    title: m.mobile_transcript_delivery_needs_you_title,
    text: m.mobile_transcript_delivery_needs_you_body,
  },
  blocked: {
    title: m.mobile_transcript_delivery_blocked_title,
    text: m.mobile_transcript_delivery_blocked_body,
  },
};

/** The causes of a stop that waited on an approval. Any other cause is a wake-up that was lost. */
const INTERACTION_CAUSES: ReadonlySet<string | null> = new Set([
  null,
  "daemon_restart",
  "provider_interrupted",
]);

const items = (value: unknown): UnknownRecord[] =>
  Array.isArray(value) ? value.filter(isRecord) : [];

const countOf = (value: unknown): number =>
  typeof value === "number" && Number.isFinite(value) ? value : 0;

/** What happened to a proposal. Null while it waits for the user. */
function proposalNote(
  proposal: UnknownRecord,
  index: number,
  payload: UnknownRecord,
  locale: Locale
): string | null {
  const own = (item: UnknownRecord) => item.proposal_index === index;
  const pick = items(payload.picks).find(own);
  if (pick?.actor === "auto_accept" || proposal.auto_accept_status === "picked") {
    return web.session_background_auto_accepted({}, { locale });
  }
  if (pick) return web.session_background_you_picked({}, { locale });
  const disposition = items(payload.dispositions).find(own);
  if (disposition?.state === "dismissed") {
    return web.session_background_dismissed({}, { locale });
  }
  const until = disposition?.state === "snoozed" ? instantOf(disposition.snoozed_until) : null;
  return until !== null && until > Date.now()
    ? m.mobile_transcript_proposal_snoozed({}, { locale })
    : null;
}

function proposalsOf(payload: UnknownRecord, locale: Locale): Proposal[] {
  return (Array.isArray(payload.proposals) ? payload.proposals : []).flatMap((value, index) => {
    const proposal = asRecord(value);
    const title = textOf(proposal.title);
    const heldUntil = instantOf(proposal.held_until);
    if (!title || (heldUntil !== null && heldUntil > Date.now())) return [];
    return [
      {
        title,
        text: textOf(proposal.body) ?? "",
        note: proposalNote(proposal, index, payload, locale),
      },
    ];
  });
}

function lostWake(payload: UnknownRecord, code: string, locale: Locale): Words {
  const detail = textOf(payload.detail);
  const value = detail === code ? null : detail?.replace(/\.$/u, "");
  const waitingFor = value
    ? web.session_background_i_was_waiting_for_value({ value }, { locale })
    : web.session_background_i_was_waiting({}, { locale });
  return {
    title: web.session_background_a_wake_up_didnt_arrive({}, { locale }),
    text: web.session_background_waiting_for_but_that_update_never_reached_me(
      { waiting_for: waitingFor },
      { locale }
    ),
  };
}

function failure(payload: UnknownRecord, locale: Locale): Words {
  const reason = textOf(payload.reason);
  switch (reason) {
    case "wake_lost":
      return lostWake(payload, reason, locale);
    case "unattended":
      return {
        title: web.session_background_paused_until_youre_back({}, { locale }),
        text: web.session_background_paused_after_steps(
          { steps: web.session_background_many({}, { locale }) },
          { locale }
        ),
      };
    case "context_exhausted":
      return {
        title: web.session_background_im_out_of_room_in_this_conversation({}, { locale }),
        text: web.session_background_this_conversation_is_full_ill_continue_in_a({}, { locale }),
      };
  }
  const incomplete =
    reason === "incomplete_read" ||
    payload.read_status === "incomplete_read" ||
    items(payload.unsatisfied_reads).length > 0;
  const title = incomplete
    ? web.session_background_couldnt_verify_this_check
    : web.session_background_i_couldnt_finish_this_check;
  const text = incomplete
    ? web.session_background_required_external_reads_were_incomplete_so_no_absence
    : web.session_background_the_check_stopped_before_it_was_done;
  return {
    title: title({}, { locale }),
    text: firstText(payload, "detail", "reason") ?? text({}, { locale }),
  };
}

function expiredApproval(payload: UnknownRecord, locale: Locale): Words {
  const provider = payload.expired_by === "provider";
  const tool = payload.tool === "provider" ? null : textOf(payload.tool);
  const subject =
    textOf(payload.resource) ?? [tool, textOf(payload.action)].filter(Boolean).join(" ");
  const title = provider ? web.session_background_didnt_happen : web.session_background_didnt_run;
  const why = provider
    ? web.session_background_the_agent_stopped_waiting_for_an_answer_before
    : web.session_background_nobody_answered_in_time_so_it_wasnt_allowed;
  return {
    title: title({}, { locale }),
    text: [subject && `\`${subject.replaceAll("`", "'")}\``, why({}, { locale })]
      .filter(Boolean)
      .join("\n\n"),
  };
}

/** What a check-in changed without a question to the user. */
function activity(payload: UnknownRecord, locale: Locale): Words {
  const calls = isRecord(payload.tool_calls) ? payload.tool_calls : null;
  const done = countOf(calls?.writes_done);
  const maybe = countOf(calls?.writes_maybe);
  const unit = done === 1 ? web.session_background_change : web.session_background_changes;
  const title = !calls
    ? web.session_background_the_check_in_made_changes({}, { locale })
    : done === 0
      ? web.session_background_the_check_in_may_have_changed_something({}, { locale })
      : web.session_background_check_changes(
          { count: formatCount(done, locale), unit: unit({}, { locale }) },
          { locale }
        );
  return { title, text: maybe > 0 ? countText(POSSIBLE_CHANGES, maybe, locale) : "" };
}

/** The words of a report without a summary and without proposals. Null for an unknown kind. */
function eventWords(kind: unknown, payload: UnknownRecord, locale: Locale): Words | null {
  switch (kind) {
    case "failure":
      return failure(payload, locale);
    case "approval_expired":
      return expiredApproval(payload, locale);
    case "activity":
      return activity(payload, locale);
    case "interrupted": {
      const cause = textOf(payload.cause);
      if (cause && !INTERACTION_CAUSES.has(cause)) return lostWake(payload, cause, locale);
      return {
        title: m.mobile_transcript_report_interrupted_title({}, { locale }),
        text: m.mobile_transcript_report_interrupted_text({}, { locale }),
      };
    }
    case "rotation_failed":
      return {
        title: web.session_background_still_in_this_conversation({}, { locale }),
        text: web.session_background_i_tried_to_start_a_fresh_conversation_and({}, { locale }),
      };
    case "rotated":
      return {
        title: web.session_background_i_started_a_new_conversation({}, { locale }),
        text: web.session_background_this_conversation_filled_up_so_im_continuing_in(
          {},
          { locale }
        ),
      };
    case "rotation_deferred":
      return {
        title: web.session_background_im_out_of_room_in_this_conversation({}, { locale }),
        text: web.session_background_this_conversation_is_full_ill_start_a_new({}, { locale }),
      };
    default:
      return null;
  }
}

/** The check of a finished turn. Null when the turn asks nothing of the user. */
function deliveryWords(payload: unknown, locale: Locale): Words | null {
  const alert = deliveryCheckAlert(payload);
  if (!alert) return null;
  const { title, text } = DELIVERY_ALERTS[alert];
  return { title: title({}, { locale }), text: text({}, { locale }) };
}

/**
 * The report of an always-on agent. The phone shows it, and the computer keeps its choices. A report
 * of a day without words also gives a row, because the card of the day takes its place.
 */
export function reportRow(data: unknown, key: string, locale: Locale): ReportRow | null {
  if (!isRecord(data) || typeof data.report_id !== "string") return null;
  const payload = asRecord(data.payload);
  const own = reportDay({ payload });
  const day = own && { day: own.day, anchorId: own.anchorId };
  const asks = data.kind === "proposal";
  const content = reportContent(data.kind, payload, locale);
  if (!content && !day) return null;
  const { title, text, proposals } = content ?? { title: "", text: "", proposals: [] };
  return { kind: "report", key, title, text, proposals, day, asks };
}

type ReportContent = Pick<ReportRow, "title" | "text" | "proposals">;

/** What a report says. Null when the phone has nothing to show for it. */
function reportContent(
  kind: unknown,
  payload: UnknownRecord,
  locale: Locale
): ReportContent | null {
  const row = (words: Words | null, proposals: Proposal[] = []): ReportContent | null =>
    words && { ...words, proposals };
  if (isDeliveryCheckPayload(payload)) return row(deliveryWords(payload, locale));
  if (textOf(payload.skill_review_id)) {
    return row({
      title: web.session_background_a_skill_is_waiting_for_review({}, { locale }),
      text: m.mobile_transcript_report_skill_review({}, { locale }),
    });
  }
  const summary = asRecord(payload.summary);
  const title = textOf(summary.title);
  const body = textOf(summary.body);
  const proposals = proposalsOf(payload, locale);
  if (proposals.length > 0) {
    const count = countText(PROPOSALS, proposals.length, locale);
    return row({ title: title ?? count, text: body ?? "" }, proposals);
  }
  if (!title && !body) {
    const words = eventWords(kind, payload, locale);
    if (words) return row(words);
  }
  const text = body ?? firstText(payload, "detail", "reason");
  if (!title && !text) return null;
  return row({ title: title ?? m.mobile_transcript_report({}, { locale }), text: text ?? "" });
}
