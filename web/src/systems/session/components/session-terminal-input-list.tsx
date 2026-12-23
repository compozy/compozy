import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Button, cn } from "@compozy/ui";
import { useState, type ReactNode } from "react";

import { terminalInputRequestTitle, type TerminalInputRequest } from "@/systems/terminal/parts";

import { useSessionTerminalInputFocusRequest } from "../hooks/use-session-terminal-input-focus";
import {
  sessionTerminalInputIsOpen,
  sessionTerminalInputNoteText,
  type SessionTerminalInput,
} from "../lib/session-terminal-input";
import {
  SessionTerminalInputCard,
  SessionTerminalInputNoteLine,
} from "./session-terminal-input-card";

/** Two questions fit above the composer. More fold behind the first one. */
const UNFOLDED_LIMIT = 2;

export interface SessionTerminalInputListProps {
  items: readonly SessionTerminalInput[];
  sessionId: string;
  canAnswer: boolean;
  onAnswer: (request: TerminalInputRequest, value: string) => void;
  onRefuse: (request: TerminalInputRequest) => void;
  /** The last line of a request was on screen long enough. */
  onLeave: (requestId: string) => void;
  onOpenTerminal?: (request: TerminalInputRequest) => void;
  renderOutput?: (item: SessionTerminalInput) => ReactNode;
  /** Fixes the clock. Tests and capture harnesses only. */
  now?: number;
}

/** The terminal requests above the composer. Each new one is announced once, politely. */
export function SessionTerminalInputList({
  items,
  sessionId,
  canAnswer,
  onAnswer,
  onRefuse,
  onLeave,
  onOpenTerminal,
  renderOutput,
  now,
}: SessionTerminalInputListProps) {
  const locale = useLocale();
  const [unfolded, setUnfolded] = useState(false);
  const jump = useSessionTerminalInputFocusRequest(sessionId);
  const open = items.filter(sessionTerminalInputIsOpen);
  const first = open[0]?.request.id;
  const folds = open.length > UNFOLDED_LIMIT;
  // A jump to a folded card unfolds the list, so the card exists to take the caret.
  const jumpsToFolded =
    folds && open.some(({ request }) => request.id === jump?.requestId && request.id !== first);
  if (jumpsToFolded && !unfolded) setUnfolded(true);
  if (!folds && unfolded) setUnfolded(false);
  // The person can type in either of two cards, so a third request must not take one away.
  const [openCount, setOpenCount] = useState(open.length);
  if (openCount !== open.length) {
    setOpenCount(open.length);
    if (folds && openCount === UNFOLDED_LIMIT) setUnfolded(true);
  }
  const visible =
    folds && !unfolded
      ? items.filter(item => !sessionTerminalInputIsOpen(item) || item.request.id === first)
      : items;

  return (
    <>
      <div role="status" aria-atomic="false" aria-relevant="additions" className="sr-only">
        {items.map(item => (
          <p key={`${item.request.id}:${item.state.kind === "settled" ? "settled" : "open"}`}>
            {item.state.kind === "settled"
              ? sessionTerminalInputNoteText(item, item.state.note, locale)
              : terminalInputRequestTitle(item.request, locale, item.program)}
          </p>
        ))}
      </div>
      {items.length > 0 ? (
        <div className="flex flex-col gap-2" data-slot="session-terminal-input-list">
          <div
            className={cn(
              "flex flex-col gap-2",
              folds && unfolded && "max-h-[min(60dvh,32rem)] overflow-y-auto"
            )}
          >
            {visible.map(item =>
              item.state.kind === "settled" ? (
                <SessionTerminalInputNoteLine
                  key={`${item.request.id}:settled`}
                  item={item}
                  note={item.state.note}
                  onLeave={() => onLeave(item.request.id)}
                />
              ) : (
                <SessionTerminalInputCard
                  key={item.request.id}
                  canAnswer={canAnswer}
                  first={item.request.id === first}
                  item={item}
                  now={now}
                  onAnswer={value => onAnswer(item.request, value)}
                  onOpenTerminal={onOpenTerminal ? () => onOpenTerminal(item.request) : undefined}
                  onRefuse={() => onRefuse(item.request)}
                  renderOutput={renderOutput ? () => renderOutput(item) : undefined}
                  sessionId={sessionId}
                />
              )
            )}
          </div>
          {folds ? (
            <Button
              aria-expanded={unfolded}
              className="self-start"
              onClick={() => setUnfolded(value => !value)}
              size="sm"
              type="button"
              variant="ghost"
            >
              {unfolded
                ? m.terminal_input_show_less({}, { locale })
                : m.terminal_input_more({ count: open.length - 1 }, { locale })}
            </Button>
          ) : null}
        </div>
      ) : null}
    </>
  );
}
