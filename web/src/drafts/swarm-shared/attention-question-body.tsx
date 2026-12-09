/**
 * Open question body inside an attention `Dock`.
 * Ported from AffectUI `decision-card-clean.tsx` onto Compozy `ChoiceList`, `ChoiceRow`,
 * `ChoiceKey`, and `ChoiceFree`. Titles wrap to two lines without truncation, and
 * "Recommended" sits on the hint line under the title so it never takes title width.
 */
import { ArrowUp, RotateCcw } from "@compozy/ui/icons";
import { useRef, type KeyboardEvent } from "react";

import {
  Button,
  ChoiceFree,
  ChoiceKey,
  ChoiceList,
  ChoiceRow,
  Dock,
  Spinner,
  StateGlyph,
  cn,
} from "@compozy/ui";

import type { SwarmAttentionItem } from "./model";

export interface AttentionQuestionBodyProps {
  item: SwarmAttentionItem;
  draft: string;
  onDraftChange: (text: string) => void;
  onAnswer: (text: string) => void;
  onRetry: () => void;
}

export function AttentionQuestionBody({
  item,
  draft,
  onDraftChange,
  onAnswer,
  onRetry,
}: AttentionQuestionBodyProps) {
  const boxRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const choices = (item.choices ?? []).slice(0, 5);
  const sending = item.status === "sending";
  const failed = item.status === "failed";

  const sendOwnWords = () => {
    const trimmed = draft.trim();
    if (!trimmed || sending) return;
    onAnswer(trimmed);
  };

  const handleContainerKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (sending || event.metaKey || event.ctrlKey || event.altKey) return;
    const target = event.target as HTMLElement;
    const inInput = target.tagName === "INPUT" || target.tagName === "TEXTAREA";
    if (inInput) return;

    const digit = Number(event.key);
    if (digit >= 1 && digit <= choices.length) {
      event.preventDefault();
      const chosen = choices[digit - 1];
      if (chosen) onAnswer(chosen.title);
      return;
    }
    if (item.allowOwnWords && digit === choices.length + 1) {
      event.preventDefault();
      inputRef.current?.focus();
      return;
    }
    const buttons = [
      ...(boxRef.current?.querySelectorAll<HTMLButtonElement>("[data-choice-idx]") ?? []),
    ];
    const currentIdx = buttons.indexOf(target as HTMLButtonElement);
    if (event.key === "ArrowDown") {
      event.preventDefault();
      if (currentIdx >= 0 && currentIdx < buttons.length - 1) buttons[currentIdx + 1]?.focus();
      else if (currentIdx === buttons.length - 1 && item.allowOwnWords) inputRef.current?.focus();
      else buttons[0]?.focus();
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      if (currentIdx > 0) buttons[currentIdx - 1]?.focus();
    }
  };

  const handleOwnInputKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "Enter") {
      event.preventDefault();
      sendOwnWords();
    } else if (event.key === "ArrowUp" && !draft) {
      event.preventDefault();
      const buttons = boxRef.current?.querySelectorAll<HTMLButtonElement>("[data-choice-idx]");
      buttons?.[buttons.length - 1]?.focus();
    }
  };

  return (
    <div
      className="flex flex-col gap-2"
      onKeyDown={handleContainerKeyDown}
      ref={boxRef}
      tabIndex={-1}
    >
      {item.detail ? <p className="m-0 text-meta text-muted-foreground">{item.detail}</p> : null}

      {sending ? (
        <Dock.Status className="flex items-center gap-2" data-testid="attention-sending" role="status">
          <Spinner className="size-3 shrink-0" />
          <span className="min-w-0 truncate">
            Sending answer{item.answerText ? `: ${item.answerText}` : "…"}
          </span>
        </Dock.Status>
      ) : null}

      {failed ? (
        <div
          className="flex items-center gap-2 text-micro text-destructive"
          data-testid="attention-failed"
          role="alert"
        >
          <StateGlyph size="sm" state="failed" still />
          <span className="min-w-0 flex-1 leading-snug">
            {item.errorCause ?? "Could not send answer."}
          </span>
          <Button
            className="shrink-0"
            data-testid="attention-retry"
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

      {choices.length > 0 ? (
        <ChoiceList aria-label={item.title} role="group">
          {choices.map((choice, index) => {
            const keyNum = index + 1;
            const picked = item.answerText === choice.title;
            const hasSubline = Boolean(choice.recommended || choice.summary);
            return (
              <ChoiceRow
                aria-keyshortcuts={String(keyNum)}
                aria-pressed={picked}
                className="items-start py-1.5"
                data-choice-idx={index}
                data-testid={`attention-choice-${keyNum}`}
                disabled={sending}
                key={choice.id}
                onClick={() => onAnswer(choice.title)}
              >
                <ChoiceKey className="mt-0.5">{keyNum}</ChoiceKey>
                <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <span className="line-clamp-2 leading-snug font-medium text-fg">
                    {choice.title}
                  </span>
                  {hasSubline ? (
                    <span className="line-clamp-2 text-micro leading-snug text-subtle">
                      {choice.recommended ? (
                        <span className="font-medium text-fg-2">Recommended</span>
                      ) : null}
                      {choice.recommended && choice.summary ? " · " : null}
                      {choice.summary}
                    </span>
                  ) : null}
                </span>
              </ChoiceRow>
            );
          })}
        </ChoiceList>
      ) : null}

      {item.allowOwnWords ? (
        <ChoiceFree className="mt-0.5">
          <div
            className={cn(
              "flex min-h-8 items-center gap-2 rounded-md border border-line bg-canvas px-2 py-1",
              "focus-within:border-line-focus",
              sending && "opacity-60"
            )}
          >
            <ChoiceKey>{choices.length + 1}</ChoiceKey>
            <input
              aria-label={`Answer in your own words: ${item.title}`}
              className="min-w-0 flex-1 bg-transparent text-small-body text-fg outline-none placeholder:text-subtle"
              data-testid="attention-own-words"
              disabled={sending}
              onChange={event => onDraftChange(event.target.value)}
              onKeyDown={handleOwnInputKeyDown}
              placeholder="Write your own answer…"
              ref={inputRef}
              type="text"
              value={draft}
            />
            <Button
              aria-label="Send answer"
              className={cn(
                "size-6 rounded-pill transition-opacity duration-fast ease-out",
                draft.trim().length > 0 ? "opacity-100" : "opacity-35"
              )}
              disabled={sending || draft.trim().length === 0}
              onClick={sendOwnWords}
              size="icon-xs"
              type="button"
              variant="primary"
            >
              <ArrowUp aria-hidden="true" className="size-3.5" />
            </Button>
          </div>
        </ChoiceFree>
      ) : null}
    </div>
  );
}
