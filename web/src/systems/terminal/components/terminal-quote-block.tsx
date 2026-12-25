import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import {
  ChevronDown,
  ChevronUp,
  Copy,
  MessagesSquare,
  Plus,
  TerminalSquare,
  X,
} from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Eyebrow,
  cn,
} from "@compozy/ui";

import { copySourcedTerminalQuote, type TerminalQuote } from "../lib/terminal-quote";
import { holdPendingTerminalQuote } from "../lib/terminal-quote-pending";

export interface TerminalQuoteBlockProps {
  quote: TerminalQuote;
  onRemove: () => void;
}

/** Quotes longer than this mount collapsed, so a large selection never buries the input. */
const TERMINAL_QUOTE_COLLAPSE_THRESHOLD = 12;

/**
 * A terminal excerpt waiting in the composer.
 *
 * Grid selections carry scrollback-relative line numbers. Edited error previews
 * identify the command or terminal without claiming a screen range.
 *
 * Any selection size fits: the excerpt scrolls inside a viewport-bounded body
 * (shorter on narrow screens), keeping the composer input and controls in view,
 * and output whitespace survives with horizontal scroll. The head chevron
 * collapses it to the source line plus a line count; quotes above the
 * threshold mount collapsed. Remove works in both states, and the envelope
 * sent to the agent is unchanged.
 */
export function TerminalQuoteBlock({ quote, onRemove }: TerminalQuoteBlockProps) {
  const locale = useLocale();

  const lineCount = quote.lines.length;
  const preview = quote.source === "error_preview";
  const source = "commandId" in quote ? quote.commandId : quote.terminalId;
  const previewLabel = m.terminal_error_quote_label({}, { locale });
  // The last number is the widest. It sets the gutter, so the columns of the output stay aligned.
  const gutter = `${String(quote.toLine ?? "").length}ch`;
  const [expanded, setExpanded] = useState(lineCount <= TERMINAL_QUOTE_COLLAPSE_THRESHOLD);
  // Every staging builds a new quote, so a replacement excerpt starts from its
  // own default even when it repeats the previous terminal and line range.
  const [shownQuote, setShownQuote] = useState(quote);
  if (shownQuote !== quote) {
    setShownQuote(quote);
    setExpanded(lineCount <= TERMINAL_QUOTE_COLLAPSE_THRESHOLD);
  }
  return (
    <Collapsible
      className="tm-quote overflow-hidden rounded-lg bg-sunken"
      data-testid="terminal-quote-block"
      onOpenChange={setExpanded}
      open={expanded}
    >
      <div className="flex min-h-7 items-center gap-1.75 pr-1 pl-3 font-mono text-micro text-subtle">
        <TerminalSquare aria-hidden="true" className="size-3 shrink-0" />
        {preview ? (
          <>
            <span className="min-w-0 truncate">{source} </span>
            <span className="shrink-0">· {previewLabel}</span>
          </>
        ) : (
          <span className="min-w-0 truncate">
            {source} {m.terminal_lines_2({}, { locale })} {quote.fromLine}–{quote.toLine}
          </span>
        )}
        {/* The count never truncates: on a phone the source id gives way first. */}
        {expanded ? null : (
          <span className="shrink-0 whitespace-nowrap" data-testid="terminal-quote-line-count">
            {" "}
            · {lineCount}{" "}
            {lineCount === 1 ? m.terminal_line({}, { locale }) : m.terminal_lines({}, { locale })}
          </span>
        )}
        <CollapsibleTrigger
          aria-label={
            expanded
              ? m.terminal_collapse_quote({}, { locale })
              : m.terminal_expand_quote({}, { locale })
          }
          className="ml-auto"
          render={<Button size="icon-xs" type="button" variant="quiet" />}
        >
          {expanded ? <ChevronDown aria-hidden="true" /> : <ChevronUp aria-hidden="true" />}
        </CollapsibleTrigger>
        <Button
          aria-label={m.terminal_remove_quote({}, { locale })}
          onClick={onRemove}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" />
        </Button>
      </div>
      <CollapsibleContent>
        {/* A quoted excerpt sits below the live grid's 12.5px — never at it. */}
        <div
          className="max-h-[25dvh] overflow-auto focus-visible:shadow-focus-inset focus-visible:outline-none px-3 pb-1.5 font-mono text-badge leading-normal text-fg-3 sm:max-h-[40dvh]"
          data-testid="terminal-quote-lines"
          role="region"
          aria-label={preview ? previewLabel : m.terminal_quoted_terminal_lines({}, { locale })}
          tabIndex={0}
        >
          {preview ? (
            <span className="block w-max min-w-full whitespace-pre">{quote.lines.join("\n")}</span>
          ) : (
            quote.lines.map((line, index) => (
              <span
                className="block w-max min-w-full whitespace-pre"
                key={`${quote.fromLine + index}`}
              >
                <span
                  aria-hidden="true"
                  className="mr-2.5 inline-block text-right text-faint select-none"
                  style={{ minWidth: gutter }}
                >
                  {quote.fromLine + index}
                </span>
                {line}
              </span>
            ))
          )}
        </div>
        {preview ? null : (
          <div className="px-3 pt-0.75 pb-2 text-eyebrow text-subtle">
            {m.terminal_line_numbers_can_shift_as_old_output_is({}, { locale })}
          </div>
        )}
      </CollapsibleContent>
    </Collapsible>
  );
}

export interface TerminalSelectionActionsProps {
  /** Absent when no session is active — the gesture then offers a way in. */
  hasActiveSession: boolean;
  /**
   * When present, Copy writes the sourced block and Start holds it for
   * create. Choose passes the quote to the host picker — it must not occupy
   * the create-only pending slot. The window owner should pass the quote
   * built from the current selection.
   */
  quote?: TerminalQuote;
  onSendToConversation: () => void;
  onChooseSession: () => void;
  onStartSession: () => void;
  onCopy: () => void;
}

/**
 * What a selection can become.
 *
 * With no active session the gesture never dead-ends: it offers picking or
 * starting one, and copying the same sourced block is always the fallback.
 */
export function TerminalSelectionActions({
  hasActiveSession,
  quote,
  onSendToConversation,
  onChooseSession,
  onStartSession,
  onCopy,
}: TerminalSelectionActionsProps) {
  const locale = useLocale();

  const handleCopy = () => {
    if (quote && quote.source !== "error_preview") {
      void copySourcedTerminalQuote(quote.terminalId, {
        startLine: quote.fromLine,
        text: quote.lines.join("\n"),
      });
      return;
    }
    onCopy();
  };
  const handleChoose = () => {
    onChooseSession();
  };
  const handleStart = () => {
    if (quote) holdPendingTerminalQuote(quote);
    onStartSession();
  };

  if (hasActiveSession) {
    return (
      <div
        aria-label={m.terminal_selection_actions({}, { locale })}
        className="relative z-10 min-w-36 flex-none rounded-lg bg-popover p-1 shadow-pop"
        data-testid="terminal-selection-actions"
        role="group"
      >
        <SelectionAction
          icon={MessagesSquare}
          label={m.terminal_send_to_conversation({}, { locale })}
          onSelect={onSendToConversation}
        />
        <SelectionAction
          icon={Copy}
          label={m.terminal_copy({}, { locale })}
          onSelect={handleCopy}
        />
      </div>
    );
  }
  return (
    <div
      aria-label={m.terminal_selection_actions_no_active_session({}, { locale })}
      className="relative z-10 min-w-36 flex-none rounded-lg bg-popover p-1 shadow-pop"
      data-testid="terminal-selection-actions-no-session"
      role="group"
    >
      <Eyebrow className="px-1.5 py-1 text-muted-foreground">
        {m.terminal_no_active_session({}, { locale })}
      </Eyebrow>
      <SelectionAction
        icon={MessagesSquare}
        label={m.terminal_choose_a_session({}, { locale })}
        onSelect={handleChoose}
      />
      <SelectionAction
        icon={Plus}
        label={m.terminal_start_a_session_with_this_quote({}, { locale })}
        onSelect={handleStart}
      />
      <SelectionAction
        icon={Copy}
        label={m.terminal_copy_as_quoted_block({}, { locale })}
        onSelect={handleCopy}
      />
    </div>
  );
}

function SelectionAction({
  icon: Icon,
  label,
  onSelect,
}: {
  icon: typeof Copy;
  label: string;
  onSelect: () => void;
}) {
  return (
    <button
      className={cn(
        "relative flex w-full cursor-default items-center gap-1.5 rounded-md px-1.5 py-1",
        "text-left text-small-body select-none",
        "hover:bg-surface-2 hover:text-fg",
        "focus-visible:bg-surface-2 focus-visible:text-fg",
        "focus-visible:shadow-focus-ring focus-visible:outline-none",
        "[&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg]:size-4"
      )}
      onClick={onSelect}
      type="button"
    >
      <Icon aria-hidden="true" />
      {label}
    </button>
  );
}
