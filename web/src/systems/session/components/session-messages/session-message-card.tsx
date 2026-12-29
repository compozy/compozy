import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import { CornerDownRight, Reply, Scissors } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { AgentMark } from "@/systems/agent/components/agent-mark";

import { SubagentAvatar } from "../subagents/subagent-avatar";
import {
  SessionMessageChip,
  SessionMessageFrame,
  SessionMessagePartyLabel,
} from "./session-message-frame";
import {
  sessionPartyMark,
  sessionPartyNoReply,
  sessionPartyPhrase,
  type SessionMessageOpen,
  type SessionMessageParty,
} from "./session-message-party";

/** How the message reached the turn; queue and direct delivery show no chip (Gap 3). */
export type SessionMessageDelivery = "pending" | "steered" | "interrupted" | "superseded";

const deliveryChips = (
  locale: Locale
): Record<SessionMessageDelivery, { label: string; icon: ReactNode }> => ({
  pending: {
    get label() {
      return m.transcript_messages_pending({}, { locale });
    },
    icon: <CornerDownRight aria-hidden="true" />,
  },
  steered: {
    get label() {
      return m.transcript_messages_steered({}, { locale });
    },
    icon: <CornerDownRight aria-hidden="true" />,
  },
  interrupted: {
    get label() {
      return m.transcript_messages_interrupted({}, { locale });
    },
    icon: <Scissors aria-hidden="true" />,
  },
  superseded: {
    get label() {
      return m.transcript_messages_superseded({}, { locale });
    },
    icon: <CornerDownRight aria-hidden="true" />,
  },
});

export interface SessionMessageCardProps {
  sender: SessionMessageParty;
  delivery: SessionMessageDelivery | null;
  /** The sender asked for this turn's answer (`notify_on_complete`). */
  replyRequested: boolean;
  /** The `in_reply_to` correlation chip; absent when the message answers nothing. */
  replyTo?: ReactNode;
  timestampMs: number | null;
  onOpenSender?: SessionMessageOpen;
  /** Attachments and skill chips, reused from the operator message. */
  attachments?: ReactNode;
  /** The message text. */
  children: ReactNode;
}

/**
 * A user turn another session sent (S1, VC-01): left-aligned and framed, with
 * the sender's provider mark, "From {title}", how it arrived, whether a reply
 * was asked for, and when. A sender without a computer address says that no reply
 * can reach it. The operator's own prompts stay right-aligned bubbles.
 */
export function SessionMessageCard({
  sender,
  delivery,
  replyRequested,
  replyTo,
  timestampMs,
  onOpenSender,
  attachments,
  children,
}: SessionMessageCardProps) {
  const locale = useLocale();

  const chip = delivery ? deliveryChips(locale)[delivery] : null;
  const superseded = delivery === "superseded";
  const name = sessionPartyPhrase("Message from", sender, locale);
  const noReply = sessionPartyNoReply(sender, locale);
  return (
    <SessionMessageFrame
      aria-label={superseded ? m.transcript_messages_name_superseded({ name }, { locale }) : name}
      aria-busy={sender.pending || undefined}
      data-testid="session-message-card"
      data-delivery={delivery ?? undefined}
      avatar={
        sender.alwaysOn ? (
          <AgentMark
            aria-hidden="true"
            appearance={sender.alwaysOn.appearance}
            label={sender.alwaysOn.label}
            quietIdle
            size={24}
            state="unknown"
          />
        ) : (
          <SubagentAvatar
            agent={sender.agentName}
            provider={sessionPartyMark(sender)}
            surface="rail"
          />
        )
      }
      header={
        <>
          <SessionMessagePartyLabel
            verb={m.transcript_messages_from({}, { locale })}
            party={sender}
            onOpen={onOpenSender}
          />
          <span className="order-last flex w-full flex-wrap items-center gap-x-1.5 gap-y-1 empty:hidden @min-[18rem]/message-header:contents">
            {chip ? (
              <SessionMessageChip icon={chip.icon} subtle={superseded}>
                {chip.label}
              </SessionMessageChip>
            ) : null}
            {replyTo}
            {replyRequested ? (
              <SessionMessageChip icon={<Reply aria-hidden="true" />}>
                {m.transcript_messages_reply_requested({}, { locale })}
              </SessionMessageChip>
            ) : null}
          </span>
        </>
      }
      timestampMs={timestampMs}
      subdued={superseded}
      footer={
        noReply ? (
          <>
            {attachments}
            <p
              className="text-transcript-caption text-subtle [overflow-wrap:anywhere]"
              data-testid="session-message-no-reply"
            >
              {noReply}
            </p>
          </>
        ) : (
          attachments
        )
      }
    >
      {children}
    </SessionMessageFrame>
  );
}
