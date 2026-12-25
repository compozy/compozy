import { useLocale } from "@compozy/i18n/react";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_chat";
import {
  ArrowUp,
  Clock,
  CornerDownRight,
  ListPlus,
  Scissors,
  TriangleAlert,
  WifiOff,
} from "@compozy/ui/icons";
import type { ComponentType } from "react";

import { cn } from "@/lib/utils";
import {
  describeSessionBusyInputRefusal,
  describeSessionBusyInputUnconfirmed,
  type SessionSendOutcome,
} from "@/systems/session";

import type { SessionComposerFeedback } from "./hooks/session-busy-input-store";

type ComposerFeedback = SessionComposerFeedback | { kind: "prompt-refusal"; message: string };

interface FeedbackNoteView {
  Glyph: ComponentType<{ className?: string }>;
  lead: string;
  rest: string;
  suffix: string | null;
  tone: "neutral" | "warning" | "info";
}

function dispositionView(outcome: SessionSendOutcome, locale: Locale): FeedbackNoteView {
  // A replayed Later send still names the parked session, not a generic replay.
  if (outcome.replayed && outcome.disposition !== "later") {
    return replayedView(outcome, locale);
  }
  switch (outcome.disposition) {
    case "steering":
      switch (outcome.steerDelivery) {
        case "pending_boundary":
          return {
            Glyph: CornerDownRight,
            lead: m.web_chat_steering({}, { locale }),
            rest: m.web_chat_waiting_for_the_active_tool_to_finish({}, { locale }),
            suffix: outcome.steerDelivery,
            tone: "neutral",
          };
        case "after_turn":
          return {
            Glyph: CornerDownRight,
            lead: m.web_chat_queued({}, { locale }),
            rest: m.web_chat_the_agent_sees_it_after_the_current_turn({}, { locale }),
            suffix: outcome.steerDelivery,
            tone: "neutral",
          };
        case "pending_injection":
          return {
            Glyph: CornerDownRight,
            lead: m.web_chat_steering({}, { locale }),
            rest: m.web_chat_the_agent_sees_it_when_the_current_tool({}, { locale }),
            suffix: outcome.steerDelivery,
            tone: "neutral",
          };
        case "interrupt_fallback":
          return {
            Glyph: Scissors,
            lead: m.web_chat_interrupted_and_replaced({}, { locale }),
            rest: m.web_chat_this_agent_cant_take_guidance_mid_turn({}, { locale }),
            suffix: outcome.steerDelivery,
            tone: "neutral",
          };
        default:
          return {
            Glyph: CornerDownRight,
            lead: m.web_chat_steering({}, { locale }),
            rest: m.web_chat_delivered_into_the_live_turn({}, { locale }),
            suffix: outcome.steerDelivery,
            tone: "neutral",
          };
      }
    case "queued":
      return {
        Glyph: ListPlus,
        lead: outcome.queuePosition
          ? m.web_chat_queued_queue_position({ queue_position: outcome.queuePosition }, { locale })
          : m.web_chat_queued({}, { locale }),
        rest: m.web_chat_runs_after_the_current_turn({}, { locale }),
        suffix: outcome.entryId,
        tone: "neutral",
      };
    case "interrupting":
      return {
        Glyph: Scissors,
        lead: m.web_chat_interrupting({}, { locale }),
        rest: m.web_chat_stopping_the_turn_then_running_your_message({}, { locale }),
        suffix: null,
        tone: "neutral",
      };
    case "later":
      return {
        Glyph: Clock,
        lead: m.web_chat_queued({}, { locale }),
        rest: m.web_chat_this_session_is_in_later({}, { locale }),
        suffix: outcome.entryId,
        tone: "neutral",
      };
    case "direct":
      return {
        Glyph: ArrowUp,
        lead: m.web_chat_turn_ended({}, { locale }),
        rest: m.web_chat_sent_as_your_next_message_instead({}, { locale }),
        suffix: null,
        tone: "neutral",
      };
  }
}

/**
 * A replay of a retained identity: the daemon already had it, so the original
 * outcome comes back and nothing was sent twice (US-007.AC-2).
 */
function replayedView(outcome: SessionSendOutcome, locale: Locale): FeedbackNoteView {
  const lead =
    outcome.disposition === "queued"
      ? outcome.queuePosition
        ? m.web_chat_queued_queue_position({ queue_position: outcome.queuePosition }, { locale })
        : m.web_chat_queued({}, { locale })
      : outcome.disposition === "steering"
        ? m.web_chat_steering({}, { locale })
        : outcome.disposition === "interrupting"
          ? m.web_chat_interrupting({}, { locale })
          : m.web_chat_sent({}, { locale });
  return {
    Glyph: outcome.disposition === "queued" ? ListPlus : CornerDownRight,
    lead,
    rest: m.web_chat_it_had_arrived_nothing_was_sent_twice({}, { locale }),
    suffix: "replayed",
    tone: "neutral",
  };
}

function splitSentence(sentence: string): Pick<FeedbackNoteView, "lead" | "rest"> {
  const separator = sentence.indexOf(" — ");
  return {
    lead: separator > 0 ? sentence.slice(0, separator) : sentence,
    rest: separator > 0 ? sentence.slice(separator) : "",
  };
}

function feedbackView(feedback: ComposerFeedback, locale: Locale): FeedbackNoteView {
  if (feedback.kind === "prompt-refusal") {
    return {
      Glyph: TriangleAlert,
      lead: "",
      rest: feedback.message,
      suffix: null,
      tone: "warning",
    };
  }
  if (feedback.kind === "disposition") {
    return dispositionView(feedback.outcome, locale);
  }
  if (feedback.kind === "unconfirmed") {
    // No proof either way: the daemon may have accepted the send before the
    // answer was lost. The strip row keeps the identity and Retry; this line
    // only says so — never "Not sent".
    return {
      Glyph: TriangleAlert,
      ...splitSentence(describeSessionBusyInputUnconfirmed(feedback.message, locale)),
      suffix: null,
      tone: "warning",
    };
  }
  const sentence = describeSessionBusyInputRefusal(feedback.refusal, locale);
  const separator = sentence.indexOf(" — ");
  // A disconnect is the client refusing before any request left: info, no code suffix.
  const disconnected = feedback.refusal.code === "disconnected";
  return {
    Glyph: disconnected ? WifiOff : TriangleAlert,
    lead: separator > 0 ? sentence.slice(0, separator) : sentence,
    rest: separator > 0 ? sentence.slice(separator) : "",
    suffix:
      feedback.refusal.code === "not_delivered" || disconnected ? null : feedback.refusal.code,
    tone: disconnected ? "info" : "warning",
  };
}

/**
 * A status inside the composer card that says what happened to the last busy
 * send: the glyph names the verb, the bold phrase names the outcome. The
 * daemon's own delivery word or entry id rides on `data-detail`, off screen. Refusals lead with
 * "Not sent" under a warning glyph — a gate is not a failure of the system.
 */
export function SessionComposerFeedbackNote({
  feedback,
  className,
}: {
  feedback: ComposerFeedback;
  className?: string;
}) {
  const locale = useLocale();
  const view = feedbackView(feedback, locale);
  return (
    <p
      className={cn(
        "flex min-w-0 items-start gap-1.5 text-form-hint leading-snug text-muted-foreground",
        className
      )}
      data-code={
        feedback.kind === "refusal"
          ? feedback.refusal.code
          : feedback.kind === "unconfirmed"
            ? "unconfirmed"
            : feedback.kind === "prompt-refusal"
              ? "prompt-refusal"
              : feedback.outcome.disposition
      }
      data-detail={view.suffix ?? undefined}
      data-kind={feedback.kind}
      data-testid="composer-feedback-note"
      role="status"
    >
      <view.Glyph
        aria-hidden="true"
        className={cn(
          "mt-0.5 size-3.5 shrink-0",
          view.tone === "warning"
            ? "text-warning"
            : view.tone === "info"
              ? "text-info"
              : "text-subtle"
        )}
      />
      <span className="min-w-0 whitespace-normal wrap-anywhere">
        <span className="font-medium text-fg">{view.lead}</span>
        {view.rest}
      </span>
    </p>
  );
}
