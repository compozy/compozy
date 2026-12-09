/**
 * Numbered question body inside `AttentionBlock`.
 * Ported from AffectUI `decision-card-clean.tsx` onto `@compozy/ui` `ChoiceList`, `ChoiceRow`,
 * `ChoiceKey`, `ChoiceHint`, and `ChoiceFree`. Supports keys 1 to 5, arrow navigation,
 * wrapping full text (never truncated), sending spinner, and failed-to-send Retry.
 */
import { ArrowUp, RotateCcw } from "@compozy/ui/icons";
import { useRef, type KeyboardEvent } from "react";

import {
  Button,
  ChoiceFree,
  ChoiceHint,
  ChoiceKey,
  ChoiceList,
  ChoiceRow,
  Dock,
  Spinner,
  cn,
} from "@compozy/ui";

import type { CatalogAttentionChoice } from "./catalog-types";

export interface AttentionQuestionProps {
  title: string;
  detail: string;
  choices: readonly CatalogAttentionChoice[];
  allowOwnWords?: boolean;
  status: "open" | "sending" | "answered" | "failed";
  answerText?: string;
  errorCause?: string;
  draft: string;
  onDraftChange: (text: string) => void;
  onAnswer: (text: string) => void;
  onRetry: () => void;
}

export function AttentionQuestion({
  title,
  detail,
  choices,
  allowOwnWords = false,
  status,
  answerText,
  errorCause,
  draft,
  onDraftChange,
  onAnswer,
  onRetry,
}: AttentionQuestionProps) {
  const inputRef = useRef<HTMLInputElement>(null);
  const capped = choices.slice(0, 5);
  const sending = status === "sending";
  const failed = status === "failed";

  const sendOwn = () => {
    const trimmed = draft.trim();
    if (!trimmed || sending) return;
    onAnswer(trimmed);
  };

  // Digit shortcuts run from a focused choice row, so the free-text input keeps its digits.
  const handleKeyDown = (event: KeyboardEvent<HTMLButtonElement>) => {
    if (sending || event.metaKey || event.ctrlKey || event.altKey) return;
    const digit = Number(event.key);
    if (digit >= 1 && digit <= capped.length) {
      event.preventDefault();
      const chosen = capped[digit - 1];
      if (chosen) onAnswer(chosen.title);
      return;
    }
    if (allowOwnWords && digit === capped.length + 1) {
      event.preventDefault();
      inputRef.current?.focus();
    }
  };

  return (
    <div className="flex flex-col gap-1.5">
      {detail ? <p className="m-0 text-meta leading-snug text-muted-foreground">{detail}</p> : null}

      <ChoiceList aria-label={title} role="group">
        {capped.map((choice, idx) => {
          const num = idx + 1;
          const picked = answerText === choice.title;
          return (
            <ChoiceRow
              aria-keyshortcuts={String(num)}
              aria-pressed={picked}
              className="py-1"
              disabled={sending}
              key={choice.id}
              onClick={() => onAnswer(choice.title)}
              onKeyDown={handleKeyDown}
            >
              <ChoiceKey>{num}</ChoiceKey>
              <span className="flex min-w-0 flex-1 flex-col text-left">
                <span className="font-medium leading-snug text-fg">{choice.title}</span>
                {choice.summary ? (
                  <span className="text-micro leading-snug text-subtle">{choice.summary}</span>
                ) : null}
              </span>
              {choice.recommended ? <ChoiceHint>Recommended</ChoiceHint> : null}
            </ChoiceRow>
          );
        })}
      </ChoiceList>

      {allowOwnWords ? (
        <ChoiceFree className="mt-0.5">
          <div
            className={cn(
              "flex min-h-8 items-center gap-2 rounded-md border border-line bg-canvas px-2 py-1 focus-within:border-line-focus",
              sending && "opacity-60"
            )}
          >
            <ChoiceKey>{capped.length + 1}</ChoiceKey>
            <input
              aria-label={`Answer in your own words: ${title}`}
              className="min-w-0 flex-1 bg-transparent text-small-body text-fg outline-none placeholder:text-subtle"
              disabled={sending}
              onChange={event => onDraftChange(event.target.value)}
              onKeyDown={event => {
                if (event.key === "Enter") {
                  event.preventDefault();
                  sendOwn();
                }
              }}
              placeholder="Write your own answer…"
              ref={inputRef}
              type="text"
              value={draft}
            />
            <Button
              aria-label="Send answer"
              className="size-6 rounded-pill"
              disabled={sending || draft.trim().length === 0}
              onClick={sendOwn}
              size="icon-xs"
              type="button"
              variant="primary"
            >
              <ArrowUp aria-hidden="true" className="size-3.5" />
            </Button>
          </div>
        </ChoiceFree>
      ) : null}

      {sending ? (
        <Dock.Status className="flex items-center gap-2" role="status">
          <Spinner className="size-3" />
          <span>Sending answer{answerText ? `: ${answerText}` : "…"}</span>
        </Dock.Status>
      ) : null}

      {failed ? (
        <div
          className="flex items-center justify-between gap-2 rounded-md border border-line bg-destructive-tint px-2.5 py-1.5 text-xs text-destructive"
          role="alert"
        >
          <span className="min-w-0 flex-1 leading-snug">
            {errorCause ?? "Couldn't send answer."}
          </span>
          <Button
            className="shrink-0"
            onClick={onRetry}
            size="xs"
            type="button"
            variant="secondary"
          >
            <RotateCcw aria-hidden="true" className="size-3" />
            Retry
          </Button>
        </div>
      ) : null}
    </div>
  );
}
