import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import { MessagePrimitive, useAuiState } from "@assistant-ui/react";
import { AlarmClock } from "@compozy/ui/icons";

import { Separator } from "@compozy/ui";

import { SessionAutomatedCard } from "@/systems/session/components/session-messages/session-automated-card";
import { SessionAttachmentGallery } from "@/systems/session/components/session-attachment-gallery";
import {
  SessionMessagePartyLabel,
  SessionMessageTime,
} from "@/systems/session/components/session-messages/session-message-frame";
import { SessionMessageCard } from "@/systems/session/components/session-messages/session-message-card";
import type { SessionMessageDelivery } from "@/systems/session/components/session-messages/session-message-card";
import { SessionMessageReplyTo } from "@/systems/session/components/session-messages/session-message-reply-to";
import { SessionReplyCard } from "@/systems/session/components/session-messages/session-reply-card";
import { useSessionLabel } from "@/systems/session/components/session-messages/use-session-label";
import { useSessionMessageOpen } from "@/systems/session/components/session-messages/use-session-message-open";
import { useSessionRuntimeRenderContext } from "@/systems/session/hooks/use-session-runtime-render-context";
import { userMessageHasText } from "@/systems/session/lib/session-attachment-items";
import type {
  SessionMessageOrigin,
  SessionMonitorWakeMeta,
  SessionMonitorWakeReason,
  SessionReplyMeta,
} from "@/systems/session/lib/session-message-payload";
import type { SessionChildWake } from "@/systems/session/lib/session-message-wakes";
import type { SteerMarkerKind } from "@/systems/session/lib/steer-marker";

import { useSessionAgentMessage, useSessionInputContent } from "./hooks/use-session-agent-message";
import { deriveMessageActions } from "./message-actions.logic";
import { UserMessageParts } from "./session-user-message";

// Interrupt-and-replace reads "Interrupted"; a live or pending steer reads
// "Steered"; the queue reads nothing (Gap 3).
function deliveryFromSteer(kind: SteerMarkerKind | undefined): SessionMessageDelivery | null {
  switch (kind) {
    case "injected":
    case "pending_injection":
    case "pending_boundary":
      return "steered";
    case "interrupt_fallback":
      return "interrupted";
    case "superseded":
      return "superseded";
    default:
      return null;
  }
}

function customTimestampMs(metadata: unknown): number | null {
  const custom = (metadata as { custom?: { timestamp?: unknown } } | undefined)?.custom;
  if (typeof custom?.timestamp !== "string") return null;
  const parsed = Date.parse(custom.timestamp);
  return Number.isNaN(parsed) ? null : parsed;
}

function messageTimestampMs(message: { content?: unknown; metadata?: unknown }): number | null {
  return customTimestampMs(message.metadata) ?? deriveMessageActions(message).timestampMs;
}

/**
 * An incoming session card retains its user role for status and estimates.
 * Its origin distinguishes it from an operator send for scroll ownership.
 */
export function SessionAgentMessage({ origin }: { origin: SessionMessageOrigin }) {
  const { message, sender, onOpen, steer, attachments } = useSessionAgentMessage(origin);
  return (
    <MessagePrimitive.Root
      className="group/message flex w-full min-w-0 justify-start pt-1 pb-transcript-turn-gap"
      data-steer={steer?.kind}
      data-origin="session"
    >
      <SessionMessageCard
        sender={sender}
        delivery={deliveryFromSteer(steer?.kind)}
        replyRequested={origin.notifyOnComplete}
        replyTo={
          origin.inReplyTo ? (
            <SessionMessageReplyTo
              replyDirection="incoming"
              inReplyTo={origin.inReplyTo}
              peerSessionId={origin.sessionId}
            />
          ) : undefined
        }
        timestampMs={messageTimestampMs(message)}
        onOpenSender={onOpen}
        attachments={
          attachments.length > 0 ? (
            <SessionAttachmentGallery items={attachments} className="mb-0 self-start" />
          ) : undefined
        }
      >
        {userMessageHasText(message.content) ? <UserMessageParts /> : null}
      </SessionMessageCard>
    </MessagePrimitive.Root>
  );
}

/** Automated inputs keep their authored body and attachments without operator controls. */
export function SessionAutomatedMessage({ source }: { source: string | null }) {
  const { message, attachments } = useSessionInputContent();
  return (
    <MessagePrimitive.Root className="flex w-full min-w-0 justify-start pt-1 pb-transcript-turn-gap">
      <SessionAutomatedCard
        source={source}
        timestampMs={messageTimestampMs(message)}
        footer={
          attachments.length > 0 ? (
            <SessionAttachmentGallery items={attachments} className="mb-0 self-start" />
          ) : undefined
        }
      >
        {userMessageHasText(message.content) ? <UserMessageParts /> : null}
      </SessionAutomatedCard>
    </MessagePrimitive.Root>
  );
}

/** A child status names its source without replaying the provider-facing wake instructions. */
export function SessionChildWakeMessage({ child }: { child: SessionChildWake }) {
  const locale = useLocale();

  const context = useSessionRuntimeRenderContext();
  const message = useAuiState(state => state.message);
  const party = useSessionLabel({
    ...child,
    currentWorkspaceId: context?.workspaceId ?? "",
  });
  const onOpen = useSessionMessageOpen();
  return (
    <MessagePrimitive.Root
      className="flex w-full max-w-140 min-w-0 flex-wrap items-center gap-2 py-2"
      data-testid="session-child-wake"
    >
      <SessionMessagePartyLabel
        verb={m.web_chat_child_session({}, { locale })}
        party={party}
        onOpen={onOpen}
      />
      <span className="text-transcript-caption text-muted-foreground">{child.outcome}</span>
      <SessionMessageTime timestampMs={messageTimestampMs(message)} />
    </MessagePrimitive.Root>
  );
}

/** One wake carries the results of several children, so it names none of them. */
export function SessionChildrenWakeMessage() {
  const locale = useLocale();

  return (
    <MessagePrimitive.Root className="w-full min-w-0 py-2">
      <Separator
        label={m.web_chat_child_session_updates({}, { locale })}
        data-testid="session-children-wake"
      />
    </MessagePrimitive.Root>
  );
}

/** Several delegated subagents can settle together. Their individual cards own the outcomes. */
export function SessionSubagentWakeMessage() {
  const locale = useLocale();

  return (
    <MessagePrimitive.Root className="w-full min-w-0 py-2">
      <Separator
        label={m.web_chat_subagent_update({}, { locale })}
        data-testid="session-subagent-wake"
      />
    </MessagePrimitive.Root>
  );
}

/** The reply wake on the sender's side (S2). */
export function SessionReplyMessage({ reply }: { reply: SessionReplyMeta }) {
  const message = useAuiState(state => state.message);
  const context = useSessionRuntimeRenderContext();
  const target = useSessionLabel({
    sessionId: reply.targetSessionId,
    workspaceId: reply.targetWorkspaceId,
    currentWorkspaceId: context?.workspaceId ?? "",
    agentName: reply.targetAgentName,
    titleAtSend: reply.targetTitle,
    address: reply,
  });
  const onOpen = useSessionMessageOpen();
  return (
    <MessagePrimitive.Root
      className="flex w-full min-w-0 justify-start pt-1 pb-transcript-turn-gap"
      data-synthetic="session_reply"
    >
      <SessionReplyCard
        target={target}
        outcome={reply.outcome}
        text={reply.text}
        truncated={reply.truncated}
        timestampMs={messageTimestampMs(message)}
        onOpenTarget={onOpen}
      />
    </MessagePrimitive.Root>
  );
}

const MONITOR_WAKE_OUTCOME = (locale: Locale): Record<SessionMonitorWakeReason, string> => ({
  get exit() {
    return m.web_chat_process_exited({}, { locale });
  },
  get match() {
    return m.web_chat_output_matched({}, { locale });
  },
  get timeout() {
    return m.web_chat_timed_out({}, { locale });
  },
  get stalled() {
    return m.web_chat_output_ended({}, { locale });
  },
  get timer_elapsed() {
    return m.web_chat_timer_elapsed({}, { locale });
  },
  get terminal_unavailable() {
    return m.web_chat_terminal_unavailable({}, { locale });
  },
  get pull_request_changed() {
    return m.web_chat_pull_request_changed({}, { locale });
  },
  get pull_request_merged() {
    return m.web_chat_pull_request_merged({}, { locale });
  },
  get pull_request_closed() {
    return m.web_chat_pull_request_closed({}, { locale });
  },
  get forge_unavailable() {
    return m.web_chat_pull_request_unavailable({}, { locale });
  },
  get fire_cap_reached() {
    return m.web_chat_wake_limit_reached({}, { locale });
  },
  get condition_met() {
    return m.web_chat_sessions_settled({}, { locale });
  },
  get unknown() {
    return m.web_chat_fired({}, { locale });
  },
});

/**
 * A monitor the agent registered fired and woke this session: a hairline in the
 * continue/subagent divider grammar, so the turn that follows has its cause.
 * The wake text is daemon-authored and never parsed.
 */
export function SessionMonitorWakeMessage({ wake }: { wake: SessionMonitorWakeMeta }) {
  const locale = useLocale();

  const outcome = MONITOR_WAKE_OUTCOME(locale)[wake.reason];
  const description = wake.description || wake.monitorId;
  return (
    <MessagePrimitive.Root className="w-full min-w-0" data-synthetic="monitor">
      <Separator
        aria-label={m.web_chat_monitor_fired_description_outcome(
          { description, outcome },
          { locale }
        )}
        className="pt-2 pb-3.5"
        data-testid="session-monitor-wake"
        label={
          <span className="inline-flex min-w-0 items-center gap-1.5 text-muted-foreground">
            <AlarmClock aria-hidden="true" className="size-3 shrink-0 text-subtle" />
            <span className="shrink-0">{m.web_chat_monitor_fired({}, { locale })}</span>
            <span className="max-w-[36ch] truncate text-fg-2" title={description}>
              {description}
            </span>
            <span aria-hidden="true" className="text-faint">
              ·
            </span>
            <span className="shrink-0">{outcome}</span>
          </span>
        }
      />
    </MessagePrimitive.Root>
  );
}
