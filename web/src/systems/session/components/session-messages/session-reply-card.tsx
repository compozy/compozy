import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import { Scissors } from "@compozy/ui/icons";

import type { SessionReplyOutcome } from "@/systems/session/lib/session-message-payload";
import { Button, cn } from "@compozy/ui";

import { MessageMarkdown } from "../message-markdown";
import { SubagentAvatar } from "../subagents/subagent-avatar";
import type { SubagentStatus } from "../subagents/types";
import {
  SessionMessageFrame,
  SessionMessagePartyLabel,
  type SessionMessageBodyTone,
} from "./session-message-frame";
import {
  canOpenSessionParty,
  sessionPartyMark,
  sessionPartyPhrase,
  type SessionMessageOpen,
  type SessionMessageParty,
} from "./session-message-party";
import { SESSION_REPLY_OUTCOME_WORD } from "./session-reply-outcome";

// The outcome dot mirrors the subagent mapping: success · danger · faint.
const OUTCOME_DOT: Record<SessionReplyOutcome, SubagentStatus> = {
  completed: "completed",
  failed: "failed",
  canceled: "canceled",
  dropped: "canceled",
  expired: "canceled",
  unknown: "canceled",
};

const FIXED_BODY = (locale: Locale): Partial<Record<SessionReplyOutcome, string>> => ({
  get dropped() {
    return m.transcript_messages_the_message_was_removed_from_the_queue_before({}, { locale });
  },
  get expired() {
    return m.transcript_messages_no_reply_arrived_in_time_the_message_may({}, { locale });
  },
  get unknown() {
    return m.transcript_messages_the_message_may_not_have_been_delivered_check({}, { locale });
  },
});

const getNoReplyText = m.transcript_messages_no_reply_text;

export interface SessionReplyCardProps {
  target: SessionMessageParty;
  outcome: SessionReplyOutcome;
  /** The target's answer, or the error summary when it failed; `""` when the turn left none. */
  text: string;
  /** The answer was cut at 12,000 characters. */
  truncated: boolean;
  timestampMs: number | null;
  onOpenTarget?: SessionMessageOpen;
}

type ReplyBody = { kind: "fixed"; text: string } | { kind: "answer"; text: string };

function replyBody(
  outcome: SessionReplyOutcome,
  text: string,
  locale: Locale = getLocale()
): ReplyBody {
  const fixed = FIXED_BODY(locale)[outcome];
  if (fixed) return { kind: "fixed", text: outcome === "unknown" ? text.trim() || fixed : fixed };
  if (text.trim() === "") return { kind: "fixed", text: getNoReplyText() };
  return { kind: "answer", text };
}

function bodyTone(outcome: SessionReplyOutcome, body: ReplyBody): SessionMessageBodyTone {
  if (body.kind === "fixed") return "quiet";
  return outcome === "failed" ? "destructive" : "default";
}

/**
 * The answer that came back to the sender (S2, VC-03): the target's mark with
 * the outcome dot, "Reply from {title}", the outcome word, and the answer.
 * Identity and outcome are the daemon's typed fields; the body is text only.
 */
export function SessionReplyCard({
  target,
  outcome,
  text,
  truncated,
  timestampMs,
  onOpenTarget,
}: SessionReplyCardProps) {
  const locale = useLocale();

  const word = SESSION_REPLY_OUTCOME_WORD[outcome];
  const body = replyBody(outcome, text, locale);
  const name = `${sessionPartyPhrase("Reply from", target, locale)}, ${word.toLowerCase()}`;
  return (
    <SessionMessageFrame
      aria-label={truncated ? m.transcript_messages_name_truncated({ name }, { locale }) : name}
      aria-busy={target.pending || undefined}
      data-testid="session-reply-card"
      data-outcome={outcome}
      avatar={
        <SubagentAvatar
          agent={target.agentName}
          provider={sessionPartyMark(target)}
          status={OUTCOME_DOT[outcome]}
          surface="rail"
        />
      }
      header={
        <>
          <SessionMessagePartyLabel
            verb={m.transcript_messages_reply_from({}, { locale })}
            party={target}
            onOpen={onOpenTarget}
          />
          <span
            className={cn(
              "shrink-0 text-transcript-caption whitespace-nowrap",
              outcome === "failed" ? "text-destructive" : "text-subtle"
            )}
            data-testid="session-reply-outcome"
          >
            {word}
          </span>
        </>
      }
      timestampMs={timestampMs}
      bodyTone={bodyTone(outcome, body)}
      footer={
        truncated ? (
          <span
            className="mt-1 flex items-center gap-1.5 border-t border-line-soft pt-1.75 text-transcript-caption text-subtle"
            data-testid="session-reply-truncated"
          >
            <Scissors aria-hidden="true" className="size-3 text-faint" />
            {m.transcript_messages_reply_truncated({}, { locale })}
            {canOpenSessionParty(target) && onOpenTarget ? (
              <>
                <span aria-hidden="true">·</span>
                <Button
                  type="button"
                  variant="link"
                  size="xs"
                  onClick={event =>
                    onOpenTarget(target, { newWindow: event.metaKey || event.ctrlKey })
                  }
                  className="h-auto px-0 text-transcript-caption text-fg-2"
                  data-testid="session-reply-read-full"
                >
                  {m.transcript_messages_read_the_full_turn({}, { locale })}
                </Button>
              </>
            ) : null}
          </span>
        ) : null
      }
    >
      {body.kind === "answer" && outcome !== "failed" ? (
        <MessageMarkdown content={body.text} compact />
      ) : (
        <p className="whitespace-pre-wrap">{body.text}</p>
      )}
    </SessionMessageFrame>
  );
}
