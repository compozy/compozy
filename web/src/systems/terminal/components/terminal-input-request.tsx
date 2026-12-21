"use client";

import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { KeyRound, MessageCircleQuestionMark } from "@compozy/ui/icons";
import { useEffect, useId, useState, type ReactNode } from "react";

import {
  Button,
  cn,
  Input,
  KindIcon,
  MonoId,
  StateGlyph,
  type StateGlyphState,
  Time,
} from "@compozy/ui";

import { terminalInputOutcomeCopy } from "../lib/terminal-copy";
import { terminalInputExpiry } from "../lib/terminal-input-expiry";
import { terminalInputRequestTitle } from "../lib/terminal-input-identity";
import { terminalRedactedInputCopy } from "../lib/terminal-redacted-marker";
import type {
  TerminalInputOutcome,
  TerminalInputRequest,
  TerminalResolvedInputRequest,
} from "../types";

export interface TerminalInputRequestCardProps {
  request: TerminalInputRequest;
  /** False only for aggregate/read-only surfaces that cannot mutate this profile. */
  canAnswer?: boolean;
  /** Names the terminal when several are asking at once. */
  showOrigin?: boolean;
  terminalTitle?: string;
  onAnswer: (input: string) => void;
  onReject: () => void;
  /** Fixes the clock. Tests and capture harnesses only. */
  now?: number;
}

const INPUT_FIELD_NAME = "terminal-input";
const EXPIRY_REFRESH_MS = 30_000;

function RequestGlyph({ redacted }: { redacted: boolean }) {
  const Glyph = redacted ? KeyRound : MessageCircleQuestionMark;
  return <KindIcon icon={Glyph} tone="well" />;
}

function RequestPin({
  request,
  showOrigin,
  terminalTitle,
  expiryLabel,
  expired,
  titleId,
  children,
}: {
  request: TerminalInputRequest;
  showOrigin: boolean;
  terminalTitle?: string;
  expiryLabel: string;
  expired: boolean;
  titleId: string;
  children?: ReactNode;
}) {
  const locale = useLocale();

  return (
    <div
      className="flex flex-col gap-2.5 border-line border-t bg-terminal-bg px-3.5 py-3"
      data-redacted={request.redacted ? "true" : undefined}
      data-testid={`terminal-input-request-${request.id}`}
    >
      <div className="flex w-full min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
        <RequestGlyph redacted={request.redacted} />
        <span className="min-w-0 wrap-anywhere text-small-body font-medium text-fg" id={titleId}>
          {terminalInputRequestTitle(request, locale)}
        </span>
        {showOrigin && terminalTitle ? (
          <span className="flex min-w-0 flex-wrap items-center gap-1.5 wrap-anywhere font-mono font-normal text-eyebrow text-subtle">
            {terminalTitle}
            <MonoId size="sm" value={request.terminal_id} />
          </span>
        ) : null}
        <span
          className={cn(
            "ml-auto flex-none font-mono font-normal text-eyebrow",
            expired ? "text-muted-foreground" : "text-faint"
          )}
          data-testid={`terminal-input-request-expiry-${request.id}`}
        >
          {expiryLabel}
        </span>
      </div>
      <p className="text-small-body wrap-anywhere text-muted-foreground">{request.reason}</p>
      <div className="rounded-lg bg-sunken px-3 py-2 font-mono text-eyebrow leading-normal wrap-anywhere whitespace-pre-wrap text-fg-3">
        {request.prompt_excerpt}
      </div>
      {children}
    </div>
  );
}

/**
 * The agent's question, pinned to the terminal it belongs to.
 *
 * A redacted answer never renders, is never stored, and never reaches the
 * agent: the field masks it, and the only thing that survives anywhere is the
 * fact that hidden input of some length happened.
 *
 * The field stays uncontrolled: a controlled one would put the secret in React
 * state and in the element's serialized `value` attribute, where a snapshot or
 * an error report could carry it off; here it exists only in the live DOM node
 * until the form is submitted and reset.
 *
 * Anyone on an interactive destination-profile attachment can answer;
 * aggregate reads and expired pins see no write row.
 */
export function TerminalInputRequestCard({
  request,
  canAnswer = true,
  showOrigin = false,
  terminalTitle,
  onAnswer,
  onReject,
  now,
}: TerminalInputRequestCardProps) {
  const locale = useLocale();

  const titleId = useId();
  const [liveNow, setLiveNow] = useState(() => now ?? Date.now());
  useEffect(() => {
    if (now !== undefined) return undefined;
    const timer = window.setInterval(() => setLiveNow(Date.now()), EXPIRY_REFRESH_MS);
    return () => window.clearInterval(timer);
  }, [now]);
  const expiry = terminalInputExpiry(request.requested_at, now ?? liveNow, locale);
  const canWrite = canAnswer && !expiry.expired;
  return (
    <RequestPin
      expired={expiry.expired}
      expiryLabel={expiry.label}
      request={request}
      showOrigin={showOrigin}
      terminalTitle={terminalTitle}
      titleId={titleId}
    >
      {canWrite ? (
        <form
          className="flex flex-wrap items-center justify-end gap-2"
          onSubmit={event => {
            event.preventDefault();
            const form = event.currentTarget;
            const answer = new FormData(form).get(INPUT_FIELD_NAME);
            onAnswer(typeof answer === "string" ? answer : "");
            form.reset();
          }}
        >
          <div className="min-w-0 flex-[1_1_12rem]">
            <Input
              aria-describedby={titleId}
              aria-label={
                request.redacted
                  ? m.terminal_hidden_input_never_shown_stored_or_sent_to({}, { locale })
                  : m.terminal_your_answer({}, { locale })
              }
              autoComplete="off"
              data-terminal-answer=""
              className={cn(request.redacted && "font-mono tracking-redacted")}
              data-testid={`terminal-input-request-field-${request.id}`}
              name={INPUT_FIELD_NAME}
              type={request.redacted ? "password" : "text"}
            />
          </div>
          <div className="flex shrink-0 items-center gap-2">
            <Button
              data-testid={`terminal-input-request-decline-${request.id}`}
              onClick={onReject}
              type="button"
              variant="secondary"
            >
              {m.terminal_decline({}, { locale })}
            </Button>
            {/* Enter in the field submits the form, so the ↵ hint is the real key. */}
            <Button
              data-testid={`terminal-input-request-send-${request.id}`}
              kbd="↵"
              type="submit"
              variant="primary"
            >
              {m.terminal_send({}, { locale })}
            </Button>
          </div>
        </form>
      ) : null}
    </RequestPin>
  );
}

// Canonical state mapping: a declined prompt is a rejection (failed); one the
// person typed past or that ran out of time was skipped (stopped).
const RESOLVED_STATES: Record<TerminalInputOutcome, StateGlyphState> = {
  answered: "done",
  rejected: "failed",
  superseded: "stopped",
  expired: "stopped",
};

export interface TerminalInputResolvedRowProps {
  request: TerminalResolvedInputRequest;
}

/**
 * A resolved question, collapsed to one quiet line.
 *
 * An answered redacted prompt states its length and nothing else — that marker
 * is the whole record, in the stream, the journal, and the replay alike.
 */
export function TerminalInputResolvedRow({ request }: TerminalInputResolvedRowProps) {
  const locale = useLocale();

  return (
    <div
      className="flex flex-none items-center gap-2 border-line border-t bg-terminal-bg px-3.5 py-3"
      data-outcome={request.outcome}
      data-testid={`terminal-input-resolved-${request.outcome}`}
    >
      <span className="grid size-6.5 flex-none place-items-center">
        <StateGlyph state={RESOLVED_STATES[request.outcome]} />
      </span>
      <span className="text-muted-foreground text-transcript-meta">
        <b className="font-semibold text-fg">
          {terminalInputOutcomeCopy(request.outcome, request.resolved_by, locale)}
        </b>
        {request.outcome === "answered" && request.redacted
          ? ` · ${terminalRedactedInputCopy(request.length, locale)}`
          : null}
        {request.outcome === "rejected"
          ? m.terminal_the_agent_was_told_no_input_is_coming({}, { locale })
          : null}
        {request.outcome === "superseded"
          ? m.terminal_the_request_was_no_longer_current({}, { locale })
          : null}
        {request.outcome === "expired"
          ? m.terminal_unanswered_for_15_minutes({}, { locale })
          : null}
        {" · "}
        <Time iso={request.resolved_at} />
      </span>
    </div>
  );
}
