import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Button, StateGlyph } from "@compozy/ui";
import { ArrowUpRight, ChevronRight } from "@compozy/ui/icons";
import { useEffect, useEffectEvent, useId, useRef, useState, type ReactNode } from "react";

import {
  TerminalInputRequestForm,
  TerminalInputRequestGlyph,
  terminalInputRequestTitle,
  useTerminalInputExpiry,
} from "@/systems/terminal/parts";

import { useSessionTerminalInputFocus } from "../hooks/use-session-terminal-input-focus";
import {
  sessionTerminalInputNoteText,
  type SessionTerminalInput,
  type SessionTerminalInputNote,
} from "../lib/session-terminal-input";

const NOTE_VISIBLE_MS = 2_000;
const ARRIVAL = "animate-in duration-base ease-out fade-in motion-reduce:animate-none";

export interface SessionTerminalInputCardProps {
  item: SessionTerminalInput;
  sessionId: string;
  /** The first card that waits. It takes the caret when the person types nowhere else. */
  first: boolean;
  /** False when this computer does not let this client operate its terminals. */
  canAnswer: boolean;
  onAnswer: (value: string) => void;
  onRefuse: () => void;
  /** Absent outside the desktop shell. */
  onOpenTerminal?: () => void;
  /** The screen of the terminal. It mounts only while the person looks at it. */
  renderOutput?: () => ReactNode;
  /** Fixes the clock. Tests and capture harnesses only. */
  now?: number;
}

/** The two ways to look at the terminal: its screen in this card, or its window. */
function CardScreen({
  onOpenTerminal,
  renderOutput,
}: Pick<SessionTerminalInputCardProps, "onOpenTerminal" | "renderOutput">) {
  const locale = useLocale();
  const outputId = useId();
  const [open, setOpen] = useState(false);
  if (!renderOutput && !onOpenTerminal) return null;
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        {renderOutput ? (
          <Button
            aria-controls={open ? outputId : undefined}
            aria-expanded={open}
            className="group -ml-2"
            onClick={() => setOpen(value => !value)}
            size="sm"
            type="button"
            variant="ghost"
          >
            <ChevronRight
              aria-hidden="true"
              className="transition-transform duration-base ease-out group-aria-expanded:rotate-90 motion-reduce:transition-none"
            />
            {open
              ? m.terminal_input_hide_output({}, { locale })
              : m.terminal_input_show_output({}, { locale })}
          </Button>
        ) : null}
        {onOpenTerminal ? (
          <Button
            className="-mr-2 ml-auto"
            onClick={onOpenTerminal}
            size="sm"
            type="button"
            variant="ghost"
          >
            {m.terminal_open_terminal({}, { locale })}
            <ArrowUpRight aria-hidden="true" />
          </Button>
        ) : null}
      </div>
      {open && renderOutput ? <div id={outputId}>{renderOutput()}</div> : null}
    </>
  );
}

/** One program that waits for a person: who asks, its prompt, and the field that answers it. */
export function SessionTerminalInputCard({
  item: { request, program, state },
  sessionId,
  first,
  canAnswer,
  onAnswer,
  onRefuse,
  onOpenTerminal,
  renderOutput,
  now,
}: SessionTerminalInputCardProps) {
  const locale = useLocale();
  const titleId = useId();
  const cardRef = useRef<HTMLElement>(null);
  const expiry = useTerminalInputExpiry(request, now);
  useSessionTerminalInputFocus(cardRef, { sessionId, requestId: request.id, first });

  return (
    <section
      ref={cardRef}
      aria-labelledby={titleId}
      className={`${ARRIVAL} flex flex-col gap-2.5 rounded-lg border border-line bg-canvas-soft p-3 text-small-body outline-none slide-in-from-bottom-1 focus-visible:shadow-focus-ring`}
      data-terminal-input-card={request.id}
      data-testid={`session-terminal-input-${request.id}`}
      tabIndex={-1}
    >
      <div className="flex items-center gap-3">
        <TerminalInputRequestGlyph redacted={request.redacted} />
        <div className="min-w-0 flex-1 space-y-0.5">
          <p className="font-medium wrap-anywhere text-fg" id={titleId}>
            {terminalInputRequestTitle(request, locale, program)}
          </p>
          {request.reason ? (
            <p className="text-meta text-pretty wrap-anywhere text-muted-foreground">
              {request.reason}
            </p>
          ) : null}
        </div>
        {expiry.label ? (
          <span className="flex-none text-meta text-subtle tabular-nums">{expiry.label}</span>
        ) : null}
      </div>
      {request.prompt_excerpt ? (
        <p className="rounded-lg bg-sunken px-3 py-2 font-mono text-eyebrow leading-normal wrap-anywhere whitespace-pre-wrap text-fg-3">
          {request.prompt_excerpt}
        </p>
      ) : null}
      {canAnswer && !expiry.expired ? (
        <TerminalInputRequestForm
          disabled={state.kind === "sending"}
          labelledBy={titleId}
          onAnswer={onAnswer}
          onReject={onRefuse}
          request={request}
        />
      ) : null}
      {canAnswer ? null : (
        <p className="text-meta text-pretty text-muted-foreground">
          {m.terminal_input_view_only({}, { locale })}
        </p>
      )}
      <CardScreen onOpenTerminal={onOpenTerminal} renderOutput={renderOutput} />
    </section>
  );
}

/** The line that takes the place of a card for two seconds, then leaves. */
export function SessionTerminalInputNoteLine({
  item,
  note,
  onLeave,
}: {
  item: SessionTerminalInput;
  note: SessionTerminalInputNote;
  onLeave: () => void;
}) {
  const locale = useLocale();
  const leave = useEffectEvent(onLeave);
  useEffect(() => {
    const timer = window.setTimeout(() => leave(), NOTE_VISIBLE_MS);
    return () => window.clearTimeout(timer);
  }, []);
  return (
    <p
      className={`${ARRIVAL} flex items-center gap-2 rounded-lg border border-line bg-canvas-soft px-3 py-2 text-meta text-muted-foreground`}
      data-note={note}
      data-testid={`session-terminal-input-note-${item.request.id}`}
    >
      <StateGlyph state={note === "sent" || note === "answered" ? "done" : "stopped"} />
      {sessionTerminalInputNoteText(item, note, locale)}
      {item.program ? <span className="font-mono text-subtle">{item.program}</span> : null}
    </p>
  );
}
