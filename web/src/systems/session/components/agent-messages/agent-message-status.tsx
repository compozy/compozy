import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import { CornerDownRight, Pause, Reply, Scissors } from "@compozy/ui/icons";

import { Button, Spinner, StatusDot, cn } from "@compozy/ui";

import {
  agentMentionDirectives,
  sessionMentionDirectives,
  sessionSkillInvocationDirectives,
} from "@/components/assistant-ui/session-directive-registry";
import { SessionDirectiveText } from "@/components/assistant-ui/session-directive-text";
import { MessageMarkdown } from "@/systems/session/components/message-markdown";
import { SessionMessageChip } from "@/systems/session/components/session-messages/session-message-frame";
import {
  canOpenSessionParty,
  sessionPartyNoReply,
  type SessionMessageOpen,
} from "@/systems/session/components/session-messages/session-message-party";
import { SESSION_REPLY_OUTCOME_WORD } from "@/systems/session/components/session-messages/session-reply-outcome";
import type { AgentMessageContent } from "@/systems/session/lib/agent-message-content";
import type { AgentMessageItem } from "@/systems/session/lib/agent-message-types";
import type { SessionReplyOutcome } from "@/systems/session/lib/session-message-payload";

import type { AgentMessagePeerView } from "./hooks/use-agent-message-peer";

type ResolvedReplyBody =
  | { kind: "fixed"; text: string }
  | { kind: "failed"; text: string }
  | { kind: "markdown"; text: string };

type DeliveryChipKind = "interim" | "held" | "steered" | "interrupted" | "superseded";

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

function resolveReplyOutcome(
  item: AgentMessageItem,
  content: AgentMessageContent
): SessionReplyOutcome {
  if (content.outcome !== null) return content.outcome;
  if (item.wait !== null && item.wait !== "open") return item.wait;
  return "completed";
}

function resolveDisplayedOutcome(
  item: AgentMessageItem,
  content: AgentMessageContent
): SessionReplyOutcome | null {
  if (item.source === "reply") {
    const outcome = resolveReplyOutcome(item, content);
    return outcome === "completed" ? null : outcome;
  }
  if (item.source !== "sent" || item.send === "failed" || item.send === "sending") {
    return null;
  }
  if (item.wait === null || item.wait === "open" || item.wait === "completed") {
    return null;
  }
  return item.wait;
}

function collectDeliveryChips(
  item: AgentMessageItem,
  content: AgentMessageContent,
  showHeld: boolean
): readonly DeliveryChipKind[] {
  const chips: DeliveryChipKind[] = [];
  if (item.interim) chips.push("interim");
  if (showHeld) chips.push("held");
  if (content.mode === "steer" || content.delivery === "steered") chips.push("steered");
  if (content.mode === "interrupt" || content.delivery === "interrupted") chips.push("interrupted");
  if (content.delivery === "superseded") chips.push("superseded");
  return chips;
}

function AgentMessageSendStatus({
  send,
  outcome,
}: {
  send: AgentMessageItem["send"];
  outcome: SessionReplyOutcome | null;
}) {
  const locale = useLocale();
  if (send === "sending") {
    return (
      <span
        className="inline-flex shrink-0 items-center gap-1.5 text-transcript-caption whitespace-nowrap text-subtle"
        data-testid="agent-message-status"
        data-state="sending"
      >
        <Spinner className="size-2.75" />
        {m.transcript_messages_sending({}, { locale })}
      </span>
    );
  }
  if (send === "failed") {
    return (
      <span
        className="inline-flex shrink-0 items-center gap-1.5 text-transcript-caption whitespace-nowrap text-destructive"
        data-testid="agent-message-status"
        data-state="failed"
      >
        <StatusDot tone="destructive" />
        {m.transcript_messages_agent_could_not_send({}, { locale })}
      </span>
    );
  }
  if (outcome === null) return null;
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center gap-1.5 text-transcript-caption whitespace-nowrap",
        outcome === "failed" ? "text-destructive" : "text-subtle"
      )}
      data-testid="agent-message-status"
      data-state={outcome}
    >
      <StatusDot tone={outcome === "failed" ? "destructive" : "faint"} />
      {SESSION_REPLY_OUTCOME_WORD(locale)[outcome]}
    </span>
  );
}

function AgentMessageDeliveryChip({ kind }: { kind: DeliveryChipKind }) {
  const locale = useLocale();
  switch (kind) {
    case "interim":
      return (
        <SessionMessageChip icon={<Reply aria-hidden="true" />}>
          {m.transcript_messages_interim_reply({}, { locale })}
        </SessionMessageChip>
      );
    case "held":
      return (
        <SessionMessageChip icon={<Pause aria-hidden="true" />}>
          {m.transcript_messages_held_until_it_resumes({}, { locale })}
        </SessionMessageChip>
      );
    case "steered":
      return (
        <SessionMessageChip icon={<CornerDownRight aria-hidden="true" />}>
          {m.transcript_messages_steered({}, { locale })}
        </SessionMessageChip>
      );
    case "interrupted":
      return (
        <SessionMessageChip icon={<Scissors aria-hidden="true" />}>
          {m.transcript_messages_interrupted({}, { locale })}
        </SessionMessageChip>
      );
    case "superseded":
      return (
        <SessionMessageChip icon={<CornerDownRight aria-hidden="true" />} subtle>
          {m.transcript_messages_superseded({}, { locale })}
        </SessionMessageChip>
      );
  }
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
  const outcome = resolveDisplayedOutcome(item, content);
  const chips = collectDeliveryChips(item, content, showHeld);
  const hasSendStatus = item.send === "sending" || item.send === "failed" || outcome !== null;
  if (!hasSendStatus && chips.length === 0) return null;

  return (
    <div className="mb-1.5 flex flex-wrap items-center gap-1.5">
      <AgentMessageSendStatus send={item.send} outcome={outcome} />
      {chips.map(kind => (
        <AgentMessageDeliveryChip key={kind} kind={kind} />
      ))}
    </div>
  );
}

function AgentMessageReplyBody({
  item,
  content,
}: {
  item: AgentMessageItem;
  content: AgentMessageContent;
}) {
  const locale = useLocale();
  const resolved = resolveReplyBody(resolveReplyOutcome(item, content), content.text, locale);
  if (resolved.kind === "fixed") {
    return <p className="whitespace-pre-wrap text-subtle">{resolved.text}</p>;
  }
  if (resolved.kind === "failed") {
    return <p className="whitespace-pre-wrap text-destructive">{resolved.text}</p>;
  }
  return <MessageMarkdown content={resolved.text} compact />;
}

function AgentMessageSentBody({
  item,
  content,
}: {
  item: AgentMessageItem;
  content: AgentMessageContent;
}) {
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

function AgentMessageReceivedBody({ content }: { content: AgentMessageContent }) {
  if (!content.text) return null;
  const metadata = content.sourceMessage?.metadata;
  const directives = sessionSkillInvocationDirectives(metadata);
  const mentions = [...sessionMentionDirectives(metadata), ...agentMentionDirectives(content.text)];
  return <SessionDirectiveText text={content.text} directives={directives} mentions={mentions} />;
}

/** Body text renderer for one drawer item, preserving reply fixed sentences, errors and directives. */
export function AgentMessageBodyContent({
  item,
  content,
}: {
  item: AgentMessageItem;
  content: AgentMessageContent;
}) {
  switch (item.source) {
    case "reply":
      return <AgentMessageReplyBody item={item} content={content} />;
    case "sent":
      return <AgentMessageSentBody item={item} content={content} />;
    case "received":
      return <AgentMessageReceivedBody content={content} />;
    case "steer":
      return content.text ? <p className="whitespace-pre-wrap">{content.text}</p> : null;
    case "answer":
      return content.text ? <MessageMarkdown content={content.text} compact /> : null;
  }
}

/** Device note when a received message came from an unaddressable remote device. */
export function AgentMessageNoReplyNote({
  item,
  primaryPeer,
}: {
  item: AgentMessageItem;
  primaryPeer: AgentMessagePeerView | null;
}) {
  const locale = useLocale();
  const noReply =
    item.source === "received" && primaryPeer
      ? sessionPartyNoReply(primaryPeer.party, locale)
      : null;
  if (!noReply) return null;
  return (
    <p
      className="mt-1 text-transcript-caption text-subtle [overflow-wrap:anywhere]"
      data-testid="session-message-no-reply"
    >
      {noReply}
    </p>
  );
}

/** Cut-reply notice with an optional link to read the full turn in the peer session. */
export function AgentMessageTruncatedFooter({
  primaryPeer,
  onOpen,
}: {
  primaryPeer: AgentMessagePeerView | null;
  onOpen?: SessionMessageOpen;
}) {
  const locale = useLocale();
  const canOpen = primaryPeer !== null && canOpenSessionParty(primaryPeer.party) && onOpen;
  return (
    <span
      className="mt-1.5 flex items-center gap-1.5 border-t border-line-soft pt-1.5 text-transcript-caption text-subtle"
      data-testid="session-reply-truncated"
    >
      <Scissors aria-hidden="true" className="size-3 text-faint" />
      {m.transcript_messages_reply_truncated({}, { locale })}
      {canOpen ? (
        <>
          <span aria-hidden="true">·</span>
          <Button
            type="button"
            variant="link"
            size="xs"
            onClick={event =>
              onOpen(primaryPeer.party, { newWindow: event.metaKey || event.ctrlKey })
            }
            className="h-auto px-0 text-transcript-caption text-fg-2"
            data-testid="session-reply-read-full"
          >
            {m.transcript_messages_read_the_full_turn({}, { locale })}
          </Button>
        </>
      ) : null}
    </span>
  );
}
