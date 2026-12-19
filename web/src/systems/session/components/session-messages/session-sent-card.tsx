import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import { ArrowUpRight, CornerDownRight, Pause, Scissors } from "@compozy/ui/icons";
import { useReducedMotionConfig } from "motion/react";
import type { ReactNode } from "react";

import type {
  SessionMessageMode,
  SessionReplyOutcome,
  SessionSentCallState,
} from "@/systems/session/lib/session-message-payload";
import { Spinner, StatusDot, cn, type StatusDotTone } from "@compozy/ui";

import {
  SessionMessageChip,
  SessionMessagePartyLabel,
  SessionMessageFrame,
} from "./session-message-frame";
import {
  sessionPartyPhrase,
  sessionPartyVerb,
  type SessionPartyVerb,
  type SessionMessageOpen,
  type SessionMessageParty,
} from "./session-message-party";

/** The sent card's right side: no state when no reply was asked for; waiting until the reply exists. */
export type SessionSentReplyState = "none" | "waiting" | SessionReplyOutcome;

const VERB: Record<SessionSentCallState, SessionPartyVerb> = {
  sending: "Sending to",
  sent: "Sent to",
  failed: "Could not send to",
};

const REPLY_WORD: Record<Exclude<SessionSentReplyState, "none">, string> = {
  get waiting() {
    return m.transcript_messages_waiting_for_reply();
  },
  get completed() {
    return m.transcript_messages_replied();
  },
  get failed() {
    return m.transcript_messages_failed();
  },
  get canceled() {
    return m.transcript_messages_canceled();
  },
  get dropped() {
    return m.transcript_messages_dropped();
  },
  get expired() {
    return m.transcript_messages_no_reply();
  },
  get unknown() {
    return m.transcript_messages_unknown();
  },
};

function sentReplyDescription(callState: SessionSentCallState, reply: SessionSentReplyState) {
  if (callState !== "sent" || reply === "none") return null;
  return REPLY_WORD[reply].toLowerCase();
}

const REPLY_TONE: Record<SessionReplyOutcome, StatusDotTone> = {
  completed: "success",
  failed: "destructive",
  canceled: "faint",
  dropped: "faint",
  expired: "faint",
  unknown: "faint",
};

function SessionSentReply({
  callState,
  reply,
}: {
  callState: SessionSentCallState;
  reply: SessionSentReplyState;
}) {
  const locale = useLocale();

  const reduced = useReducedMotionConfig();
  if (callState === "sending") {
    return (
      <span
        className="inline-flex shrink-0 items-center gap-1.5 text-transcript-caption whitespace-nowrap text-subtle"
        data-testid="session-sent-reply-state"
        data-state="sending"
      >
        <Spinner className="size-2.75" />
        {m.transcript_messages_sending({}, { locale })}
      </span>
    );
  }
  if (callState === "failed" || reply === "none") return null;
  const tone: StatusDotTone = reply === "waiting" ? "success" : REPLY_TONE[reply];
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center gap-1.5 text-transcript-caption whitespace-nowrap",
        tone === "success"
          ? "text-muted-foreground"
          : tone === "destructive"
            ? "text-destructive"
            : "text-subtle"
      )}
      data-testid="session-sent-reply-state"
      data-state={reply}
    >
      <StatusDot tone={tone} className={cn(reply === "waiting" && !reduced && "animate-pulse")} />
      {REPLY_WORD[reply]}
    </span>
  );
}

/** How the send landed: Steered or Interrupted from the daemon's delivery, and Held for a paused agent. */
function SessionSentChips({ mode, held }: { mode: SessionMessageMode; held: boolean }) {
  const locale = useLocale();

  return (
    <>
      {mode === "steer" ? (
        <SessionMessageChip icon={<CornerDownRight aria-hidden="true" />}>
          {m.transcript_messages_steered({}, { locale })}
        </SessionMessageChip>
      ) : null}
      {mode === "interrupt" ? (
        <SessionMessageChip icon={<Scissors aria-hidden="true" />}>
          {m.transcript_messages_interrupted({}, { locale })}
        </SessionMessageChip>
      ) : null}
      {held ? (
        <SessionMessageChip icon={<Pause aria-hidden="true" />}>
          {m.transcript_messages_held_until_it_resumes({}, { locale })}
        </SessionMessageChip>
      ) : null}
    </>
  );
}

export interface SessionSentCardProps {
  target: SessionMessageParty;
  callState: SessionSentCallState;
  mode: SessionMessageMode;
  /** The full message; on a failed call, the error replaces it. */
  text: string;
  error: string | null;
  reply: SessionSentReplyState;
  /** The `in_reply_to` correlation chip; absent when the send answers nothing. */
  replyTo?: ReactNode;
  timestampMs: number | null;
  onOpenTarget?: SessionMessageOpen;
  /** The target is paused: the message waits for its resume (S12). */
  held?: boolean;
}

/**
 * A `compozy__session_prompt` call in the sender's transcript (S3, VC-04): one
 * row with the arrow-out tile, "Sent to {title}", the steer or interrupt chip,
 * the full message, and whether the target answered.
 */
export function SessionSentCard({
  target,
  callState,
  mode,
  text,
  error,
  reply,
  replyTo,
  timestampMs,
  onOpenTarget,
  held = false,
}: SessionSentCardProps) {
  const locale = useLocale();

  const failed = callState === "failed";
  const verb = VERB[callState];
  const body = failed ? (error ?? text) : text;
  const replyWord = sentReplyDescription(callState, reply);
  const showHeld = held && !failed;
  const name = `${sessionPartyPhrase(verb, target)}${showHeld ? m.transcript_messages_held_until_it_resumes_2({}, { locale }) : ""}`;
  return (
    <SessionMessageFrame
      aria-label={replyWord ? `${name}, ${replyWord}` : name}
      aria-busy={target.pending || undefined}
      data-testid="session-sent-card"
      data-state={callState}
      data-reply={reply}
      data-held={held || undefined}
      bodyTone={failed ? "destructive" : "default"}
      timestampMs={timestampMs}
      avatar={
        <span
          aria-hidden="true"
          className={cn(
            "grid size-6 place-items-center rounded-full border bg-surface-2",
            failed
              ? "border-destructive/40 text-destructive"
              : "border-line-strong text-muted-foreground"
          )}
        >
          <ArrowUpRight className="size-3.5" />
        </span>
      }
      header={
        <>
          <SessionMessagePartyLabel
            verb={sessionPartyVerb(verb)}
            party={target}
            onOpen={onOpenTarget}
          />
          <SessionSentChips mode={mode} held={showHeld} />
          {replyTo}
          <SessionSentReply callState={callState} reply={reply} />
        </>
      }
    >
      {body ? (
        <p
          dir="auto"
          className="wrap-anywhere whitespace-pre-wrap"
          data-testid="session-sent-line-two"
        >
          {body}
        </p>
      ) : null}
    </SessionMessageFrame>
  );
}
