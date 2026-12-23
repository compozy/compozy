"use client";

import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { KeyRound, MessageCircleQuestionMark } from "@compozy/ui/icons";
import { useId, type ReactNode } from "react";

import { cn, KindIcon, MonoId, StateGlyph, type StateGlyphState, Time } from "@compozy/ui";

import { useTerminalInputExpiry } from "../hooks/use-terminal-input-expiry";
import { terminalInputOutcomeCopy } from "../lib/terminal-copy";
import { terminalInputRequestTitle } from "../lib/terminal-input-identity";
import { terminalRedactedInputCopy } from "../lib/terminal-redacted-marker";
import type {
  TerminalInputOutcome,
  TerminalInputRequest,
  TerminalResolvedInputRequest,
} from "../types";
import { TerminalInputRequestForm } from "./terminal-input-request-form";

export interface TerminalInputRequestCardProps {
  request: TerminalInputRequest;
  /** False only for aggregate/read-only surfaces that cannot mutate this profile. */
  canAnswer?: boolean;
  /** Names the terminal when several are asking at once. */
  showOrigin?: boolean;
  terminalTitle?: string;
  /** The program that reads the answer, when the daemon knows it. */
  program?: string;
  onAnswer: (input: string) => void;
  onReject: () => void;
  /** Fixes the clock. Tests and capture harnesses only. */
  now?: number;
}

/** The key of a hidden answer, or the question mark of a plain one. */
export function TerminalInputRequestGlyph({ redacted }: { redacted: boolean }) {
  const Glyph = redacted ? KeyRound : MessageCircleQuestionMark;
  return <KindIcon icon={Glyph} tone="well" />;
}

function RequestPin({
  request,
  showOrigin,
  terminalTitle,
  program,
  expiryLabel,
  expired,
  titleId,
  children,
}: {
  request: TerminalInputRequest;
  showOrigin: boolean;
  terminalTitle?: string;
  program?: string;
  expiryLabel: string;
  expired: boolean;
  titleId: string;
  children?: ReactNode;
}) {
  const locale = useLocale();

  return (
    <div
      className="flex flex-col gap-2.5 border-line border-t bg-canvas px-3.5 py-3"
      data-redacted={request.redacted ? "true" : undefined}
      data-testid={`terminal-input-request-${request.id}`}
    >
      <div className="flex w-full min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
        <TerminalInputRequestGlyph redacted={request.redacted} />
        <span className="min-w-0 wrap-anywhere text-small-body font-medium text-fg" id={titleId}>
          {terminalInputRequestTitle(request, locale, program)}
        </span>
        {showOrigin && terminalTitle ? (
          <span className="flex min-w-0 flex-wrap items-center gap-1.5 wrap-anywhere font-mono font-normal text-eyebrow text-subtle">
            {terminalTitle}
            <MonoId size="sm" value={request.terminal_id} />
          </span>
        ) : null}
        {expiryLabel ? (
          <span
            className={cn(
              "ml-auto flex-none font-mono font-normal text-eyebrow",
              expired ? "text-muted-foreground" : "text-faint"
            )}
            data-testid={`terminal-input-request-expiry-${request.id}`}
          >
            {expiryLabel}
          </span>
        ) : null}
      </div>
      {request.reason ? (
        <p className="text-small-body wrap-anywhere text-muted-foreground">{request.reason}</p>
      ) : null}
      {/* The daemon read a detected prompt off the screen above, so it is not said twice. */}
      {request.source === "detected" ? null : (
        <div className="rounded-lg bg-sunken px-3 py-2 font-mono text-eyebrow leading-normal wrap-anywhere whitespace-pre-wrap text-fg-3">
          {request.prompt_excerpt}
        </div>
      )}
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
 * Anyone on an interactive destination-profile attachment can answer;
 * aggregate reads and expired pins see no write row.
 */
export function TerminalInputRequestCard({
  request,
  canAnswer = true,
  showOrigin = false,
  terminalTitle,
  program,
  onAnswer,
  onReject,
  now,
}: TerminalInputRequestCardProps) {
  const titleId = useId();
  const expiry = useTerminalInputExpiry(request, now);
  const canWrite = canAnswer && !expiry.expired;
  return (
    <RequestPin
      expired={expiry.expired}
      expiryLabel={expiry.label}
      request={request}
      showOrigin={showOrigin}
      terminalTitle={terminalTitle}
      program={program}
      titleId={titleId}
    >
      {canWrite ? (
        <TerminalInputRequestForm
          labelledBy={titleId}
          onAnswer={onAnswer}
          onReject={onReject}
          request={request}
        />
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
      className="flex flex-none items-center gap-2 border-line border-t bg-canvas px-3.5 py-3"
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
