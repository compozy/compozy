import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import { CornerDownRight, Pause, Reply, Scissors } from "@compozy/ui/icons";

import { Spinner, StatusDot, cn } from "@compozy/ui";

import {
  agentMentionDirectives,
  sessionMentionDirectives,
  sessionSkillInvocationDirectives,
} from "@/components/assistant-ui/session-directive-registry";
import { SessionDirectiveText } from "@/components/assistant-ui/session-directive-text";
import { MessageMarkdown } from "@/systems/session/components/message-markdown";
import { SessionMessageChip } from "@/systems/session/components/session-messages/session-message-frame";
import { SESSION_REPLY_OUTCOME_WORD } from "@/systems/session/components/session-messages/session-reply-outcome";
import type { AgentMessageContent } from "@/systems/session/lib/agent-message-content";
import type { AgentMessageItem } from "@/systems/session/lib/agent-message-types";
import type { SessionReplyOutcome } from "@/systems/session/lib/session-message-payload";

type ResolvedReplyBody =
  | { kind: "fixed"; text: string }
  | { kind: "failed"; text: string }
  | { kind: "markdown"; text: string };

function resolveReplyBody(
  outcome: SessionReplyOutcome,
  text: string,
  locale: Locale
): ResolvedReplyBody {
  if (outcome === "dropped") {
    return {
      kind: "fixed",
      text: m.transcript_messages_the_message_was_removed_from_the_queue_before({}, { locale }),
    };
  }
  if (outcome === "expired") {
    return {
      kind: "fixed",
      text: m.transcript_messages_no_reply_arrived_in_time_the_message_may({}, { locale }),
    };
  }
  if (outcome === "unknown") {
    return {
      kind: "fixed",
      text:
        text.trim() ||
        m.transcript_messages_the_message_may_not_have_been_delivered_check({}, { locale }),
    };
  }
  if (text.trim() === "") {
    return { kind: "fixed", text: m.transcript_messages_no_reply_text({}, { locale }) };
  }
  if (outcome === "failed") {
    return { kind: "failed", text };
  }
  return { kind: "markdown", text };
}

/**
 * Status words and delivery chips for a drawer bubble: sending spinner, failed send, non-completed
 * reply outcomes, interim reply, held for a paused agent, and steer/interrupt/superseded delivery.
 */
export function AgentMessageStatusChips({
  item,
  content,
  showHeld,
}: {
  item: AgentMessageItem;
  content: AgentMessageContent;
  showHeld: boolean;
}) {
  const locale = useLocale();
  const replyOutcome: SessionReplyOutcome | null =
    item.source === "reply"
      ? (content.outcome ?? (item.wait && item.wait !== "open" ? item.wait : "completed"))
      : item.source === "sent" &&
          item.send !== "failed" &&
          item.send !== "sending" &&
          item.wait !== null &&
          item.wait !== "open" &&
          item.wait !== "completed"
        ? item.wait
        : null;

  const showOutcome = replyOutcome !== null && replyOutcome !== "completed";
  const showSending = item.send === "sending";
  const showFailedSend = item.send === "failed";
  const showSteer = content.mode === "steer" || content.delivery === "steered";
  const showInterrupt = content.mode === "interrupt" || content.delivery === "interrupted";
  const showSuperseded = content.delivery === "superseded";

  if (
    !showSending &&
    !showFailedSend &&
    !showOutcome &&
    !item.interim &&
    !showHeld &&
    !showSteer &&
    !showInterrupt &&
    !showSuperseded
  ) {
    return null;
  }

  return (
    <div className="mb-1.5 flex flex-wrap items-center gap-1.5">
      {showSending ? (
        <span
          className="inline-flex shrink-0 items-center gap-1.5 text-transcript-caption whitespace-nowrap text-subtle"
          data-testid="agent-message-status"
          data-state="sending"
        >
          <Spinner className="size-2.75" />
          {m.transcript_messages_sending({}, { locale })}
        </span>
      ) : null}
      {showFailedSend ? (
        <span
          className="inline-flex shrink-0 items-center gap-1.5 text-transcript-caption whitespace-nowrap text-destructive"
          data-testid="agent-message-status"
          data-state="failed"
        >
          <StatusDot tone="destructive" />
          {m.transcript_messages_agent_could_not_send({}, { locale })}
        </span>
      ) : null}
      {showOutcome ? (
        <span
          className={cn(
            "inline-flex shrink-0 items-center gap-1.5 text-transcript-caption whitespace-nowrap",
            replyOutcome === "failed" ? "text-destructive" : "text-subtle"
          )}
          data-testid="agent-message-status"
          data-state={replyOutcome}
        >
          <StatusDot tone={replyOutcome === "failed" ? "destructive" : "faint"} />
          {SESSION_REPLY_OUTCOME_WORD(locale)[replyOutcome]}
        </span>
      ) : null}
      {item.interim ? (
        <SessionMessageChip icon={<Reply aria-hidden="true" />}>
          {m.transcript_messages_interim_reply({}, { locale })}
        </SessionMessageChip>
      ) : null}
      {showHeld ? (
        <SessionMessageChip icon={<Pause aria-hidden="true" />}>
          {m.transcript_messages_held_until_it_resumes({}, { locale })}
        </SessionMessageChip>
      ) : null}
      {showSteer ? (
        <SessionMessageChip icon={<CornerDownRight aria-hidden="true" />}>
          {m.transcript_messages_steered({}, { locale })}
        </SessionMessageChip>
      ) : null}
      {showInterrupt ? (
        <SessionMessageChip icon={<Scissors aria-hidden="true" />}>
          {m.transcript_messages_interrupted({}, { locale })}
        </SessionMessageChip>
      ) : null}
      {showSuperseded ? (
        <SessionMessageChip icon={<CornerDownRight aria-hidden="true" />} subtle>
          {m.transcript_messages_superseded({}, { locale })}
        </SessionMessageChip>
      ) : null}
    </div>
  );
}

/** Body text renderer for one drawer item, preserving reply fixed sentences, errors and directives. */
export function AgentMessageBodyContent({
  item,
  content,
}: {
  item: AgentMessageItem;
  content: AgentMessageContent;
}) {
  const locale = useLocale();

  if (item.source === "reply") {
    const outcome: SessionReplyOutcome =
      content.outcome ?? (item.wait && item.wait !== "open" ? item.wait : "completed");
    const resolved = resolveReplyBody(outcome, content.text, locale);
    if (resolved.kind === "fixed") {
      return <p className="whitespace-pre-wrap text-subtle">{resolved.text}</p>;
    }
    if (resolved.kind === "failed") {
      return <p className="whitespace-pre-wrap text-destructive">{resolved.text}</p>;
    }
    return <MessageMarkdown content={resolved.text} compact />;
  }

  if (item.source === "sent") {
    if (item.send === "failed") {
      const errorText = content.error ?? content.text;
      return errorText ? (
        <p className="whitespace-pre-wrap text-destructive" data-testid="agent-message-error">
          {errorText}
        </p>
      ) : null;
    }
    return content.text ? <MessageMarkdown content={content.text} compact authored /> : null;
  }

  if (item.source === "received") {
    if (!content.text) return null;
    const metadata = content.sourceMessage?.metadata;
    const directives = sessionSkillInvocationDirectives(metadata);
    const mentions = [
      ...sessionMentionDirectives(metadata),
      ...agentMentionDirectives(content.text),
    ];
    return <SessionDirectiveText text={content.text} directives={directives} mentions={mentions} />;
  }

  if (item.source === "steer") {
    return content.text ? <p className="whitespace-pre-wrap">{content.text}</p> : null;
  }

  return content.text ? <MessageMarkdown content={content.text} compact /> : null;
}
